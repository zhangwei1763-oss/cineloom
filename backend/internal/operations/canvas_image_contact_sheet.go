package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"infinite-canvas/backend/internal/assets"
	"infinite-canvas/backend/internal/mediatools"
	"infinite-canvas/backend/internal/model"
)

type ContactSheetResources interface {
	OpenContactSheetSource(context.Context, string, string) (io.ReadCloser, error)
	SaveContactSheet(context.Context, string, string, []byte, int, int) (*model.Resource, error)
}

func registerCanvasImageContactSheetOp(r *Registry) {
	r.Register(Op{
		ID: "canvas.image.contact_sheet", Category: "media", Scope: ScopeCanvas, AssistantCanvas: true, ReplaySafe: true,
		Summary: "无损拼接画布上选定的多张图片，可指定列数和行数（例如 6 张做 3 列 × 2 行），省略时自动排版。按传入顺序输出原尺寸 PNG，不缩放、不裁切、不生图，本地免费。",
		Params:  json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"canvasId":{"type":"string"},"expectedRevision":{"type":"integer","minimum":0},"nodeIds":{"type":"array","items":{"type":"string","minLength":1},"minItems":2,"maxItems":36,"uniqueItems":true,"description":"按希望拼接的顺序传入已完成图片节点；从左到右，从上到下"},"columns":{"type":"integer","minimum":1,"maximum":36,"description":"列数，省略时根据图片数量自动计算"},"rows":{"type":"integer","minimum":1,"maximum":36,"description":"行数，省略时自动计算；末尾空格透明"},"title":{"type":"string","maxLength":80,"description":"输出图片节点名称"}},"required":["canvasId","expectedRevision","nodeIds"]}`),
		Handler: opCanvasImageContactSheet,
	})
}

func opCanvasImageContactSheet(ctx *Context, raw json.RawMessage) (any, error) {
	var args struct {
		CanvasID         string   `json:"canvasId"`
		ExpectedRevision *int64   `json:"expectedRevision"`
		NodeIDs          []string `json:"nodeIds"`
		Columns          int      `json:"columns"`
		Rows             int      `json:"rows"`
		Title            string   `json:"title"`
	}
	if err := decodeParams(raw, &args); err != nil {
		return nil, err
	}
	if args.ExpectedRevision == nil || *args.ExpectedRevision < 0 || strings.TrimSpace(args.CanvasID) == "" {
		return nil, InvalidArg("invalid_contact_sheet_inputs", "需要当前画布与版本")
	}
	layout, err := mediatools.ResolveContactSheetLayout(len(args.NodeIDs), args.Columns, args.Rows)
	if err != nil {
		return nil, InvalidArg("invalid_contact_sheet_layout", err.Error())
	}
	port, ok := ctx.Domain.(ContactSheetResources)
	if !ok {
		return nil, Unsupported("contact_sheet_unavailable", "当前工作区没有本地拼图工具")
	}
	rawDoc, err := ctx.Domain.UserCanvasProject(ctx.UserID, args.CanvasID)
	if err != nil {
		return nil, mapDomainError(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(rawDoc, &doc); err != nil {
		return nil, AsError(err)
	}
	if rev := canvasRevision(doc); rev != *args.ExpectedRevision {
		return nil, Conflict("revision_conflict", "画布已变化，请重新核对选择的图片", map[string]any{"currentRevision": rev})
	}

	seen := make(map[string]bool, len(args.NodeIDs))
	resourceIDs := make([]string, len(args.NodeIDs))
	var right, top float64
	for i, id := range args.NodeIDs {
		id = strings.TrimSpace(id)
		if seen[id] || id == "" {
			return nil, InvalidArg("invalid_contact_sheet_inputs", fmt.Sprintf("第 %d 格的图片节点为空或重复", i+1))
		}
		seen[id] = true
		args.NodeIDs[i] = id
		node := findDocNode(doc, id)
		if node == nil || node["type"] != "image" {
			return nil, InvalidArg("contact_sheet_image_required", fmt.Sprintf("第 %d 格需要同一画布上的图片节点", i+1))
		}
		metadata, _ := node["metadata"].(map[string]any)
		primary := make(map[string]bool, 3)
		if resourceID := strings.TrimSpace(digestString(metadata, "resourceId")); resourceID != "" {
			primary[resourceID] = true
		}
		for _, key := range []string{"storageKey", "content"} {
			if resourceID := assets.ResourceID(digestString(metadata, key)); resourceID != "" {
				primary[resourceID] = true
			}
		}
		state := digestString(metadata, "status")
		if len(primary) != 1 || (state != "" && state != "success" && state != "idle") {
			return nil, PreconditionFailed("contact_sheet_image_not_ready", fmt.Sprintf("第 %d 格没有唯一的已就绪图片，请先等换品完成", i+1), nil)
		}
		for resourceID := range primary {
			resourceIDs[i] = resourceID
		}
		x, y, w, _ := nodeGeometry(node, "image")
		if i == 0 {
			right, top = x+w, y
		} else {
			right, top = max(right, x+w), min(top, y)
		}
	}
	data, width, height, err := mediatools.ComposeContactSheet(ctx.Context, len(resourceIDs), layout, func(i int) (io.ReadCloser, error) {
		resource, err := ctx.Domain.OwnedReadyResource(ctx.UserID, resourceIDs[i])
		if err != nil || resource == nil || !strings.HasPrefix(strings.ToLower(resource.MimeType), "image/") {
			return nil, fmt.Errorf("图片不在本工作区或未就绪")
		}
		body, err := port.OpenContactSheetSource(ctx.Context, ctx.UserID, resource.ID)
		if err != nil {
			return nil, fmt.Errorf("无法读取本地图片")
		}
		return body, nil
	})
	if err != nil {
		return nil, PreconditionFailed("contact_sheet_compose_failed", err.Error(), nil)
	}
	if err := verifyTurnOpenBeforeDeriveCommit(ctx, args.CanvasID); err != nil {
		return nil, err
	}
	if err := ctx.Context.Err(); err != nil {
		return nil, err
	}
	result, err := port.SaveContactSheet(ctx.Context, ctx.UserID, ctx.OperationID, data, width, height)
	if err != nil {
		return nil, mapDomainError(err)
	}

	title := strings.TrimSpace(args.Title)
	if title == "" {
		title = fmt.Sprintf("宫格图 · %d×%d", layout.Columns, layout.Rows)
	}
	title = canvasDeliveryTitle(doc, title)
	nodeID := newDerivedNodeID("grid")
	w, h := derivedMediaNodeSize("image", *result)
	node := buildDerivedMediaNode(nodeID, "image", title, right+96, top, w, h, *result, args.NodeIDs[0], map[string]any{
		"derivedKind":                   "image_contact_sheet",
		"contactSheetSourceNodeIds":     args.NodeIDs,
		"contactSheetSourceResourceIds": resourceIDs,
		"contactSheetColumns":           layout.Columns,
		"contactSheetRows":              layout.Rows,
	})
	doc["nodes"] = append(canvasNodes(doc), node)
	encoded, err := json.Marshal(doc)
	if err != nil {
		return nil, AsError(err)
	}
	summary, _, err := ctx.Domain.CommitUserCanvasDocument(ctx.UserID, args.CanvasID, *args.ExpectedRevision, encoded)
	if err != nil {
		return nil, mapDomainError(err)
	}
	return map[string]any{"canvasId": args.CanvasID, "nodeId": nodeID, "resourceId": result.ID, "title": title,
		"nodeIds": args.NodeIDs, "columns": layout.Columns, "rows": layout.Rows, "width": width, "height": height, "mimeType": result.MimeType, "lossless": true, "revision": summary.Revision, "local": true, "charged": false}, nil
}
