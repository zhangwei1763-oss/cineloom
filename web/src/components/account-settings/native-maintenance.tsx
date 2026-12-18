import { UpdateRelocation } from "@/components/layout/update-relocation";
import { useDesktopUpdate } from "@/hooks/use-desktop-update";
import { getSharedDesktopUpdateController, readUpdatePreferences, saveUpdatePreferences, desktopUpdateProgressLabel } from "@/services/desktop-update";
import { App, Button, Switch } from "antd";
import { useEffect, useState } from "react";
import { getDesktopAppBinding } from "@/services/desktop-runtime";
import { StorageRow } from "@/pages/settings/storage-layout";

export function BackgroundSetting() {
    const api = getDesktopAppBinding();
    const { message } = App.useApp();
    const [enabled, setEnabled] = useState<boolean>();
    const [busy, setBusy] = useState(false);
    useEffect(() => {
        let active = true;
        api?.BackgroundOnClose?.().then(v => { if (active) setEnabled(v); }).catch(() => { if (active) message.error("读取关闭偏好失败"); });
        return () => { active = false; };
    }, [api, message]);
    if (!api?.SetBackgroundOnClose) return null;
    return <div className="account-setting-row">
        <div><h3>关闭主窗口后继续运行</h3><p>开启后任务继续执行。Windows 从托盘恢复，macOS 点击程序坞恢复。退出应用请使用托盘菜单或 ⌘Q。</p></div>
        <Switch aria-label="关闭主窗口后继续运行" disabled={enabled === undefined} checked={enabled} loading={busy}
            onChange={async next => {
                setBusy(true);
                try { await api.SetBackgroundOnClose!(next); setEnabled(next); }
                catch (e) { message.error(String(e)); }
                finally { setBusy(false); }
            }} />
    </div>;
}

export function CacheSetting({ kind, title }: {kind: "preview" | "temporary"; title: string}) {
    const api = getDesktopAppBinding();
    const { message, modal } = App.useApp();
    const [busy, setBusy] = useState(false);
    const [result, setResult] = useState("");
    if (!api?.ReviewCache) return null;
    const review = api.ReviewCache;
    async function scan() {
        setBusy(true);
        try {
            const r = await review(kind, "");
            const label = r.count + " 个文件 · " + (r.bytes / 1048576).toFixed(2) + " MB";
            setResult(label);
            if (!r.count) return;
            modal.confirm({
                title: "清理" + title + "？",
                content: label + "。仅删除超过 24 小时的缓存，不删除原始素材、模型或项目。此操作无法撤销。",
                okText: "确认清理", cancelText: "取消", okButtonProps: {danger: true},
                async onOk() {
                    setBusy(true);
                    try {
                        const done = await review(kind, r.digest);
                        setResult("已清理 " + done.count + " 个文件");
                    } catch (e) { setResult(""); message.error(String(e)); }
                    finally { setBusy(false); }
                },
            });
        } catch (e) { setResult(""); message.error(String(e)); }
        finally { setBusy(false); }
    }
    return <StorageRow name={title} value={result || "仅扫描超过 24 小时的文件，确认后清理"} action={<Button loading={busy} onClick={scan}>扫描</Button>} />;
}

export function UpdateSetting() {
    const updater = useDesktopUpdate();
    const { state } = updater;
    const { message, modal } = App.useApp();
    const [prefs, setPrefs] = useState(readUpdatePreferences);
    if (updater.runtime !== "desktop") return null;
    const disabled = state.status === "disabled";
    const busy = updater.actionBusy || updater.persistBusy || ["checking", "downloading", "installing"].includes(state.status);
    const labels = { check: "启动时及每小时检查更新", download: "发现新版后后台下载", notify: "下载完成后通知我" };
    const status = {
        disabled: state.error || "此版本未启用签名更新，请手动安装支持更新的发行版。",
        idle: "可手动检查更新", checking: "正在检查更新", available: "发现新版本",
        downloading: "正在下载 " + desktopUpdateProgressLabel(state), ready: "已下载，安装将重启应用",
        installing: "正在准备安装", error: state.error || "更新失败",
    }[state.status];
    async function act() {
        if (state.status === "ready") return updater.install();
        if (state.status === "available") return updater.download();
        if (state.status === "error") return updater.retry();
        await updater.check();
        if (updater.snapshot.runtime === "desktop" && getSharedDesktopUpdateController().getSnapshot().state.status === "idle") message.success("当前已是最新版本");
    }
    return <>
        <div className="account-setting-row">
            <div><h3>软件更新 · {state.currentVersion}</h3><p role="status">{status} {state.latestVersion}</p>
                {state.status === "error" && <UpdateRelocation error={state.error} />}
        {state.releaseNotes && <Button type="link" onClick={() => modal.info({ title: "版本说明", content: <div style={{whiteSpace:"pre-wrap"}}>{state.releaseNotes}</div> })}>查看版本说明</Button>}
            </div>
            <Button disabled={disabled || busy} loading={busy} onClick={() => void act()}>
                {state.status === "ready" ? "安装并重启" : state.status === "available" ? "下载更新" : state.status === "error" ? "重试更新" : "检查更新"}
            </Button>
        </div>
        {!disabled && (Object.keys(labels) as Array<keyof typeof labels>).map(key =>
            <div key={key} className="account-setting-row"><h3>{labels[key]}</h3>
                <Switch aria-label={labels[key]} disabled={key === "download" && !prefs.check} checked={prefs[key] && (key !== "download" || prefs.check)}
                    onChange={value => {
                        const next = { ...prefs, [key]: value };
                        try { saveUpdatePreferences(next); setPrefs(next); }
                        catch { message.error("无法保存更新偏好"); }
                    }} />
            </div>)}
    </>;
}
