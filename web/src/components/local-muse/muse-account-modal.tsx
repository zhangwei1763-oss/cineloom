import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Input, Modal, Popconfirm, Space, Tag } from "antd";
import { useEffect, useRef, useState } from "react";
import {
    cancelMuseLogin, deleteMuseAccount, getMuseLogin, importMuseAccount, keepaliveMuseAccounts,
    listMuseAccounts, startMuseLogin, testMuseAccount, type LocalServiceStatus, type MuseAccount, type MuseLoginStatus,
} from "@/services/api/local-services";

const accountKey = ["muse-accounts"];
const loginKey = ["muse-login"];
export const isMuseLoginActive = (state?: MuseLoginStatus) =>
    state?.status === "opening" || state?.status === "waiting_login" || state?.status === "uploading";
export const isMuseAccountUsable = (account: MuseAccount) =>
    account.enabled && account.ok === true && account.essential_ok !== false &&
    (!account.expires_at || account.expires_at * 1000 > Date.now());
export const getMuseAccountStateLabel = (account: MuseAccount) => {
    if (!account.enabled) return "已停用";
    if (account.expires_at && account.expires_at * 1000 <= Date.now()) return "已过期";
    if (account.ok === false || account.essential_ok === false) return "需重新登录";
    return isMuseAccountUsable(account) ? "可用" : "待测试";
};

export function MuseAccountModal({ open, onClose, service }: { open: boolean; onClose: () => void; service?: LocalServiceStatus }) {
    const { message } = App.useApp();
    const cache = useQueryClient();
    const [label, setLabel] = useState("");
    const [credential, setCredential] = useState("");
    const [busy, setBusy] = useState(false);
    const pendingLogin = useRef(false);
    const ready = service?.state === "running" || service?.state === "external";
    const accounts = useQuery({ queryKey: accountKey, enabled: open && ready, queryFn: ({ signal }) => listMuseAccounts(signal), retry: false });
    const login = useQuery({
        queryKey: loginKey, enabled: open, retry: false,
        queryFn: ({ signal }) => getMuseLogin(signal),
        refetchInterval: (query) => isMuseLoginActive(query.state.data) || query.state.status === "error" ? 1_000 : false,
        refetchIntervalInBackground: true,
    });
    const status = login.data;
    const rows = accounts.data?.accounts ?? [];
    useEffect(() => {
        if (status?.status !== "succeeded" || !pendingLogin.current) return;
        pendingLogin.current = false;
        setLabel("");
        void cache.invalidateQueries({ queryKey: accountKey });
        void message.success(status.message || "Muse 账号已导入");
    }, [cache, message, status?.message, status?.status]);
    useEffect(() => {
        if (!open) setCredential("");
    }, [open]);

    const act = async (fn: () => Promise<void>) => {
        setBusy(true);
        try {
            await fn();
        } catch (error) {
            void message.error(error instanceof Error ? error.message : "Muse 账号操作失败");
        } finally {
            setBusy(false);
        }
    };
    const refresh = () => cache.invalidateQueries({ queryKey: accountKey });
    const updateLogin = async (action: () => Promise<MuseLoginStatus>) => {
        await cache.cancelQueries({ queryKey: loginKey });
        cache.setQueryData(loginKey, await action());
    };

    return (
        <Modal open={open} onCancel={onClose} footer={null} title="Muse 账号管理" width={680}>
            <div className="space-y-4" style={{ color: "var(--user-ink)" }}>
                <Space wrap>
                    <Tag color={ready ? "green" : "default"}>Muse2API {ready ? "运行中" : "未运行"}</Tag>
                    <span>已验证可用 {ready ? rows.filter(isMuseAccountUsable).length : 0} / {ready ? rows.length : 0}</span>
                    <Button disabled={!ready || busy} onClick={() => void act(async () => {
                        const result = await keepaliveMuseAccounts();
                        void message.info(result.status === "busy" ? "保活已在运行" : "保活请求已处理");
                        await refresh();
                    })}>全池保活</Button>
                    {ready && service?.adminUrl && (
                        <Button
                            type="link"
                            size="small"
                            className="px-1"
                            onClick={() => {
                                const targetUrl = service.adminUrl;
                                if (!targetUrl) return;
                                if (window.runtime?.BrowserOpenURL) {
                                    window.runtime.BrowserOpenURL(targetUrl);
                                    return;
                                }
                                window.open(targetUrl, "_blank", "noopener,noreferrer");
                            }}
                        >
                            打开完整后台
                        </Button>
                    )}
                </Space>
                {accounts.isError && <Alert type="error" message={accounts.error.message} action={<Button onClick={() => void accounts.refetch()}>重试</Button>} />}
                {ready && accounts.isFetching && !accounts.data && <p>正在读取账号…</p>}
                {ready && accounts.isSuccess && rows.length === 0 && <p>暂无 Muse 账号</p>}
                {ready && rows.map((account) => (
                    <div key={account.id} className="flex flex-wrap items-center justify-between gap-2 rounded-lg border p-2" style={{ borderColor: "var(--user-border)" }}>
                        <Space wrap>
                            <strong>{account.label || account.id}</strong>
                            <Tag color={isMuseAccountUsable(account) ? "green" : "default"}>{getMuseAccountStateLabel(account)}</Tag>
                            {account.quota?.found && <span>{account.quota.weekly_used_pct != null && `本周剩余约 ${Math.max(0, 100 - account.quota.weekly_used_pct)}%`} {account.quota.extra_left}</span>}
                        </Space>
                        <Space>
                            <Button size="small" disabled={busy} onClick={() => void act(async () => {
                                const result = await testMuseAccount(account.id);
                                if (result.ok) void message.success("会话有效");
                                else void message.warning("未确认会话有效，请检查账号状态");
                                await refresh();
                            })}>测试</Button>
                            <Popconfirm title="移除该 Muse 账号？" okText="确认移除" cancelText="取消" onConfirm={() => act(async () => {
                                await deleteMuseAccount(account.id);
                                await refresh();
                            })}>
                                <Button size="small" danger disabled={busy}>删除</Button>
                            </Popconfirm>
                        </Space>
                    </div>
                ))}
                <Input value={label} onChange={(event) => setLabel(event.target.value)} placeholder="账号备注（可选）" maxLength={80} />
                <p style={{ color: "var(--user-ink-muted)" }}>登录窗口使用独立 Chrome 配置。登录成功后，Muse 会话仅导入本机 Muse2API。</p>
                <Space wrap>
                    <Button type="primary" disabled={!ready || busy || isMuseLoginActive(status)} onClick={() => void act(async () => {
                        await updateLogin(() => startMuseLogin(label.trim()));
                        pendingLogin.current = true;
                    })}>添加 Muse 账号（弹出登录窗口）</Button>
                    {isMuseLoginActive(status) && <Button disabled={busy || status?.status === "uploading"} onClick={() => void act(() => updateLogin(cancelMuseLogin))}>取消登录</Button>}
                </Space>
                {status?.message && <Alert type={status.status === "failed" ? "error" : status.status === "succeeded" ? "success" : "info"} message={status.message} />}
                {login.isError && <Alert type="warning" message="暂时无法读取登录状态，正在重试" />}
                <details>
                    <summary className="cursor-pointer">手动导入账号凭证</summary>
                    <Space direction="vertical" className="mt-2 w-full">
                        <Input.TextArea autoComplete="off" spellCheck={false} value={credential} onChange={(event) => setCredential(event.target.value)} placeholder="粘贴你的 Muse 账号凭证" rows={3} maxLength={16_384} />
                        <Button disabled={!ready || busy || !credential.trim()} onClick={() => void act(async () => {
                            const result = await importMuseAccount(label.trim(), credential.trim());
                            setCredential("");
                            if (result.incomplete) void message.warning("已导入，但凭证缺少必要字段");
                            else void message.success("Muse 账号已导入");
                            await refresh();
                        })}>导入账号</Button>
                    </Space>
                </details>
            </div>
        </Modal>
    );
}
