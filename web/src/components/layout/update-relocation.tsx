import { App, Button } from "antd";
import { useState } from "react";
import { getDesktopAppBinding } from "@/services/desktop-runtime";

export function UpdateRelocation({ error }: { error: string }) {
    const [copying, setCopying] = useState(false);
    const { modal, message } = App.useApp();
    const move = getDesktopAppBinding()?.MoveToApplications;
    if (!move || !error.includes("只读隔离目录")) return null;
    const relocate = async () => {
        setCopying(true);
        try {
            modal.info({ title: "请从应用程序目录重新打开", content: await move() });
        } catch (e) {
            message.error(String(e));
        } finally {
            setCopying(false);
        }
    };
    return <Button loading={copying} onClick={() => void relocate()}>移至应用程序目录</Button>;
}
