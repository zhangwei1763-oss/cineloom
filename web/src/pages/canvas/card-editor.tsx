import { App, Button, Input, Select } from "antd";
import { useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { useAssetStore } from "@/stores/use-asset-store";
import type { CanvasNodeData } from "@/types/canvas";

const kinds = {
    主体卡: ["material", "轮廓、材质、色彩"],
    角色卡: ["character", "脸型、发型、服装"],
    场景卡: ["environment", "空间布局、光线、色调"],
    商品卡: ["prop", "商品型号、包装、标识"],
} as const;

export function CardEditor({node, close}:{node: CanvasNodeData; close:()=>void}) {
    const {message} = App.useApp();
    const [kind,setKind] = useState<keyof typeof kinds>("主体卡");
    const [name,setName] = useState(node.title || "");
    const [rules,setRules] = useState("");
    const save = () => {
        const m = node.metadata;
        if (!m?.storageKey || !name.trim() || !rules.trim()) return;
        const url = m.content?.startsWith("blob:") ? "" : m.content || "";
        try {
            useAssetStore.getState().addAsset({
                kind:"image", source:"画布", category:kinds[kind][0], tags:["主体卡", ...(kind==="主体卡"?[]:[kind])],
                title:name.trim(), coverUrl:url, metadata:{cardKind:kind,cardRules:rules.trim()},
                data:{storageKey:m.storageKey,dataUrl:url,width:m.naturalWidth || node.width,height:m.naturalHeight || node.height,bytes:m.bytes || 0,mimeType:m.mimeType || "image/png"}
            });
            message.success(kind+"已加入素材库"); close();
        } catch { message.error("无法保存，请检查图片及名称"); }
    };
    return <AppModal open title="保存到素材库" footer={null} onCancel={close}>
        <div className="flex flex-col gap-3">
            <Select value={kind} options={Object.keys(kinds).map(value=>({value,label:value}))} onChange={setKind}/>
            <Input value={name} maxLength={64} placeholder="名称" onChange={e=>setName(e.target.value)}/>
            <Input.TextArea rows={4} value={rules} maxLength={2000} placeholder={"需要保持一致的"+kinds[kind][1]} onChange={e=>setRules(e.target.value)}/>
            <Button type="primary" disabled={!name.trim() || !rules.trim()} onClick={save}>保存{kind}</Button>
        </div>
    </AppModal>;
}
