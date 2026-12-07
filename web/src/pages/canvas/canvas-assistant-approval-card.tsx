import { Button } from "antd";

import type {
    AssistantPendingApproval,
    AssistantProductionMandate,
    CreateAssistantMandateInput,
} from "@/services/api/agent-assistant";

export const AUTO_EXECUTE_MANDATE_INPUT: CreateAssistantMandateInput = {
    maxAmountCny: 10000,
    maxUnquotedCount: 500,
    expiresInMinutes: 24 * 60,
};

const KIND_LABELS: Record<string, string> = {
    image: "图片生成",
    video: "视频生成",
    audio: "配音/音频",
    media_review: "媒体审片",
    media_transcribe: "云端转写",
    media_upscale: "画质超分",
    media_erase: "视频智能擦除",
    workspace_config: "工作区配置",
    plugin_install: "安装插件",
    skill_install: "安装技能",
};

const WORKSPACE_APPROVAL_KINDS = new Set(["workspace_config", "plugin_install", "skill_install"]);

export function formatMandateCny(amount: number): string {
    if (!Number.isFinite(amount) || amount <= 0) return "¥0";
    if (Math.abs(amount - Math.round(amount)) < 0.005) {
        return `¥${Math.round(amount)}`;
    }
    return `¥${amount.toFixed(2)}`;
}

type ApprovalCardProps = {
    approval: AssistantPendingApproval;
    busy?: boolean;
    disabled?: boolean;
    feedback?: string;
    onApproveOnce: (proposalId: string) => void;
    onApproveMandate: (proposalId: string, mandate: CreateAssistantMandateInput) => void;
    onReject: (proposalId: string) => void;
};

export function CanvasAssistantApprovalCard({
    approval,
    busy = false,
    disabled = false,
    feedback,
    onApproveOnce,
    onApproveMandate,
    onReject,
}: ApprovalCardProps) {
    const rawKinds = approval.kinds || (approval.kind ? [approval.kind] : []);
    const isWorkspaceChange =
        rawKinds.length > 0 &&
        rawKinds.every((k) => WORKSPACE_APPROVAL_KINDS.has(k));
    const kindLabels = rawKinds
        .map((k) => KIND_LABELS[k] || k)
        .filter(Boolean);
    const summaryLine =
        approval.summary?.trim() ||
        approval.message?.trim() ||
        (isWorkspaceChange ? "助手请求执行一项工作区变更，请确认是否继续。" : "助手请求调用外部模型执行生成，请确认是否继续。");

    const handleApproveAutoRun = () => {
        onApproveMandate(approval.proposalId, AUTO_EXECUTE_MANDATE_INPUT);
    };

    return (
        <div className="canvas-assistant-card" role="region" aria-label={isWorkspaceChange ? "待批准工作区变更" : "待确认外部模型调用"}>
            <div className="canvas-assistant-proposal-head">
                <span className="canvas-assistant-proposal-status-row">
                    <span className="canvas-assistant-status-dot" data-tone="pending" aria-hidden="true" />
                    <span>{isWorkspaceChange ? "待批准 · 工作区变更" : "待确认 · 外部模型调用"}</span>
                </span>
            </div>
            <div className="canvas-assistant-proposal-lines">
                <div>{summaryLine}</div>
                {kindLabels.length > 0 ? (
                    <div className="canvas-assistant-meta">{isWorkspaceChange ? `操作类型：${kindLabels.join(" · ")}` : `涉及能力：${kindLabels.join(" · ")}`}</div>
                ) : null}
            </div>
            {feedback ? (
                <span className="canvas-assistant-meta canvas-assistant-failed" role="status">
                    {feedback}
                </span>
            ) : null}
            <div className="canvas-assistant-card-actions">
                <Button
                    size="small"
                    type="primary"
                    autoInsertSpace={false}
                    loading={busy}
                    disabled={disabled}
                    onClick={() => onApproveOnce(approval.proposalId)}
                >
                    {isWorkspaceChange ? "确认执行" : "批准本次"}
                </Button>
                {!isWorkspaceChange ? (
                    <Button
                        size="small"
                        autoInsertSpace={false}
                        loading={busy}
                        disabled={disabled}
                        onClick={handleApproveAutoRun}
                    >
                        批准并开启自动执行
                    </Button>
                ) : null}
                <Button
                    size="small"
                    autoInsertSpace={false}
                    disabled={busy || disabled}
                    onClick={() => onReject(approval.proposalId)}
                >
                    拒绝
                </Button>
            </div>
        </div>
    );
}

type MandateBarProps = {
    mandate: AssistantProductionMandate | null | undefined;
    busy?: boolean;
    readOnly?: boolean;
    onRevoke: () => void;
};

export function CanvasAssistantMandateBar({ mandate, busy = false, readOnly = false, onRevoke }: MandateBarProps) {
    if (!mandate || mandate.status !== "active") return null;
    return (
        <div className="canvas-assistant-mandate-bar" role="status" aria-label="自动执行模式已开启">
            <div className="canvas-assistant-mandate-info">
                <span className="canvas-assistant-proposal-status-row">
                    <span className="canvas-assistant-status-dot" data-tone="active" aria-hidden="true" />
                    <span>自动执行已开启</span>
                </span>
                <span className="canvas-assistant-meta">
                    当前画布将连续调用模型出片，不再逐次弹窗确认
                </span>
            </div>
            {!readOnly ? (
                <Button size="small" loading={busy} onClick={onRevoke}>
                    切回逐次确认
                </Button>
            ) : null}
        </div>
    );
}
