import React, { useCallback, useEffect, useState } from "react";
import { createRoot, type Root } from "react-dom/client";

import {
    activateLicense,
    deactivateLicense,
    fetchLicenseStatus,
    refreshLicense,
    type LicenseStatus,
} from "@/services/api/license";

const DEFAULT_WECHAT = "FNjj_11";

function formatExpiry(unixSec?: number): string {
    if (!unixSec) return "-";
    try {
        return new Date(unixSec * 1000).toLocaleString("zh-CN", {
            year: "numeric",
            month: "2-digit",
            day: "2-digit",
            hour: "2-digit",
            minute: "2-digit",
        });
    } catch {
        return String(unixSec);
    }
}

function formatPlanLabel(plan?: string, durationDays?: number): string {
    switch (plan) {
        case "day":
            return "天卡";
        case "week":
            return "周卡";
        case "month":
            return "月卡";
        case "quarter":
            return "季卡";
        case "year":
            return "年卡";
        default:
            return durationDays ? `${durationDays} 天卡` : "标准授权";
    }
}

async function copyText(text: string): Promise<boolean> {
    try {
        if (navigator.clipboard?.writeText) {
            await navigator.clipboard.writeText(text);
            return true;
        }
    } catch {
        // fallback below
    }
    try {
        const ta = document.createElement("textarea");
        ta.value = text;
        ta.style.position = "fixed";
        ta.style.opacity = "0";
        document.body.appendChild(ta);
        ta.select();
        document.execCommand("copy");
        document.body.removeChild(ta);
        return true;
    } catch {
        return false;
    }
}

export function LicenseActivationScreen({
    initialStatus,
    onActivated,
}: {
    initialStatus: LicenseStatus;
    onActivated: (status: LicenseStatus) => void | Promise<void>;
}) {
    const [status, setStatus] = useState<LicenseStatus>(initialStatus);
    const [code, setCode] = useState("");
    const [submitting, setSubmitting] = useState(false);
    const [refreshing, setRefreshing] = useState(false);
    const [errorMsg, setErrorMsg] = useState<string>("");
    const [copiedKey, setCopiedKey] = useState<"wechat" | "machine" | null>(null);

    const wechatId = (status.wechat || DEFAULT_WECHAT).trim();
    const purchaseUrl = (status.purchaseUrl || "").trim();
    const needsOnlineReverify =
        status.reason === "offline_grace_expired" || status.reason === "clock_rollback";

    const triggerCopy = async (value: string, kind: "wechat" | "machine") => {
        if (!value) return;
        const ok = await copyText(value);
        if (ok) {
            setCopiedKey(kind);
            window.setTimeout(() => setCopiedKey((cur) => (cur === kind ? null : cur)), 2000);
        }
    };

    const handleActivate = async (e?: React.FormEvent) => {
        if (e) e.preventDefault();
        const trimmed = code.trim().toUpperCase();
        if (!trimmed) {
            setErrorMsg("请输入卡密后再点击激活");
            return;
        }
        setSubmitting(true);
        setErrorMsg("");
        try {
            const next = await activateLicense(trimmed);
            setStatus(next);
            if (next.licensed) {
                await onActivated(next);
            } else {
                setErrorMsg(next.message || "激活未生效，请核对卡密状态");
            }
        } catch (err) {
            setErrorMsg(err instanceof Error ? err.message : "激活失败，请稍后重试");
        } finally {
            setSubmitting(false);
        }
    };

    const handleRefresh = async () => {
        setRefreshing(true);
        setErrorMsg("");
        try {
            const next = await refreshLicense();
            setStatus(next);
            if (next.licensed) {
                await onActivated(next);
            } else {
                setErrorMsg(next.message || "当前仍未激活");
            }
        } catch (err) {
            setErrorMsg(err instanceof Error ? err.message : "联网验证失败");
        } finally {
            setRefreshing(false);
        }
    };

    return (
        <div
            style={{
                position: "fixed",
                inset: 0,
                zIndex: 99999,
                display: "flex",
                alignItems: "center",
                justifyContent: "center",
                padding: "24px",
                background: "radial-gradient(circle at top, #182235 0%, #0b0f19 65%)",
                color: "#f1f5f9",
                fontFamily:
                    '"SF Pro Display","SF Pro Text","PingFang SC","Microsoft YaHei","Helvetica Neue",sans-serif',
                overflowY: "auto",
            }}
        >
            <div
                style={{
                    width: "100%",
                    maxWidth: "460px",
                    background: "rgba(17, 24, 39, 0.92)",
                    border: "1px solid rgba(148, 163, 184, 0.18)",
                    borderRadius: "18px",
                    padding: "28px 28px 24px",
                    boxShadow: "0 24px 64px rgba(0, 0, 0, 0.55)",
                    backdropFilter: "blur(16px)",
                }}
            >
                <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", marginBottom: "10px" }}>
                    <div style={{ fontSize: "21px", fontWeight: 700, letterSpacing: "0.01em", color: "#f8fafc" }}>
                        CineLoom 商业版激活
                    </div>
                    <span
                        style={{
                            fontSize: "12px",
                            padding: "3px 10px",
                            borderRadius: "999px",
                            background: "rgba(59, 130, 246, 0.16)",
                            color: "#93c5fd",
                            border: "1px solid rgba(59, 130, 246, 0.3)",
                        }}
                    >
                        一机一码
                    </span>
                </div>

                <p style={{ margin: "0 0 18px", fontSize: "13px", lineHeight: 1.6, color: "#94a3b8" }}>
                    请输入已购买的授权卡密以解锁完整功能。激活后自动绑定当前设备，支持短期离线使用。
                </p>

                {(status.message || errorMsg) && (
                    <div
                        style={{
                            marginBottom: "16px",
                            padding: "10px 12px",
                            borderRadius: "10px",
                            fontSize: "13px",
                            lineHeight: 1.5,
                            background: errorMsg
                                ? "rgba(239, 68, 68, 0.14)"
                                : status.reason === "not_activated"
                                    ? "rgba(59, 130, 246, 0.1)"
                                    : "rgba(245, 158, 11, 0.14)",
                            border: errorMsg
                                ? "1px solid rgba(239, 68, 68, 0.35)"
                                : status.reason === "not_activated"
                                    ? "1px solid rgba(59, 130, 246, 0.25)"
                                    : "1px solid rgba(245, 158, 11, 0.35)",
                            color: errorMsg
                                ? "#fca5a5"
                                : status.reason === "not_activated"
                                    ? "#bfdbfe"
                                    : "#fcd34d",
                        }}
                    >
                        {errorMsg || status.message}
                    </div>
                )}

                <form onSubmit={(e) => void handleActivate(e)}>
                    <label
                        htmlFor="cineloom-license-input"
                        style={{ display: "block", fontSize: "12px", fontWeight: 600, color: "#cbd5e1", marginBottom: "6px" }}
                    >
                        授权卡密
                    </label>
                    <input
                        id="cineloom-license-input"
                        type="text"
                        autoFocus
                        autoComplete="off"
                        spellCheck={false}
                        placeholder="例如：CL-XXXX-XXXX-XXXX"
                        value={code}
                        onChange={(e) => {
                            setCode(e.target.value);
                            if (errorMsg) setErrorMsg("");
                        }}
                        disabled={submitting || refreshing}
                        style={{
                            width: "100%",
                            boxSizing: "border-box",
                            padding: "11px 13px",
                            borderRadius: "10px",
                            border: "1px solid rgba(148, 163, 184, 0.28)",
                            background: "rgba(15, 23, 42, 0.9)",
                            color: "#f8fafc",
                            fontSize: "14px",
                            fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
                            letterSpacing: "0.04em",
                            outline: "none",
                        }}
                    />

                    <div style={{ display: "flex", gap: "10px", marginTop: "14px" }}>
                        <button
                            type="submit"
                            disabled={submitting || refreshing}
                            style={{
                                flex: 1,
                                padding: "11px 16px",
                                borderRadius: "10px",
                                border: "none",
                                background: submitting ? "#334155" : "linear-gradient(135deg, #2563eb, #3b82f6)",
                                color: "#ffffff",
                                fontSize: "14px",
                                fontWeight: 600,
                                cursor: submitting ? "not-allowed" : "pointer",
                            }}
                        >
                            {submitting ? "正在联网验证..." : "激活并进入"}
                        </button>
                        {needsOnlineReverify && (
                            <button
                                type="button"
                                disabled={submitting || refreshing}
                                onClick={() => void handleRefresh()}
                                style={{
                                    padding: "11px 14px",
                                    borderRadius: "10px",
                                    border: "1px solid rgba(148, 163, 184, 0.3)",
                                    background: "rgba(30, 41, 59, 0.9)",
                                    color: "#e2e8f0",
                                    fontSize: "13px",
                                    fontWeight: 500,
                                    cursor: refreshing ? "not-allowed" : "pointer",
                                }}
                            >
                                {refreshing ? "刷新中..." : "联网刷新"}
                            </button>
                        )}
                    </div>
                </form>

                {/* 购买与售后引导 */}
                <div
                    style={{
                        marginTop: "20px",
                        padding: "14px 16px",
                        borderRadius: "12px",
                        background: "rgba(16, 185, 129, 0.08)",
                        border: "1px solid rgba(16, 185, 129, 0.24)",
                    }}
                >
                    <div style={{ fontSize: "13px", fontWeight: 600, color: "#6ee7b7", marginBottom: "6px" }}>
                        还没有卡密？购买授权 / 换机解绑
                    </div>
                    <div style={{ fontSize: "12.5px", lineHeight: 1.6, color: "#cbd5e1" }}>
                        添加客服微信获取 <strong>天卡 / 周卡 / 月卡</strong>，或联系人工处理换机解绑：
                    </div>
                    <div
                        style={{
                            display: "flex",
                            alignItems: "center",
                            justifyContent: "space-between",
                            gap: "10px",
                            marginTop: "10px",
                            padding: "8px 12px",
                            borderRadius: "8px",
                            background: "rgba(15, 23, 42, 0.75)",
                            border: "1px solid rgba(16, 185, 129, 0.25)",
                        }}
                    >
                        <div style={{ fontSize: "13px", color: "#f8fafc" }}>
                            微信号：
                            <strong
                                style={{
                                    fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
                                    color: "#34d399",
                                    fontSize: "14px",
                                    marginLeft: "4px",
                                }}
                            >
                                {wechatId}
                            </strong>
                        </div>
                        <button
                            type="button"
                            onClick={() => void triggerCopy(wechatId, "wechat")}
                            style={{
                                padding: "5px 10px",
                                borderRadius: "6px",
                                border: "1px solid rgba(52, 211, 153, 0.4)",
                                background: copiedKey === "wechat" ? "rgba(16, 185, 129, 0.25)" : "transparent",
                                color: "#6ee7b7",
                                fontSize: "12px",
                                cursor: "pointer",
                            }}
                        >
                            {copiedKey === "wechat" ? "已复制" : "复制微信号"}
                        </button>
                    </div>
                    {purchaseUrl && (
                        <div style={{ marginTop: "8px", textAlign: "right" }}>
                            <a
                                href={purchaseUrl}
                                target="_blank"
                                rel="noreferrer"
                                style={{ fontSize: "12px", color: "#93c5fd", textDecoration: "none" }}
                            >
                                访问官网 / 购买说明 ({purchaseUrl}) →
                            </a>
                        </div>
                    )}
                </div>

                {/* 设备指纹 */}
                {status.machineId && (
                    <div
                        style={{
                            marginTop: "14px",
                            display: "flex",
                            alignItems: "center",
                            justifyContent: "space-between",
                            gap: "8px",
                            fontSize: "11.5px",
                            color: "#64748b",
                        }}
                    >
                        <span
                            style={{
                                fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
                                overflow: "hidden",
                                textOverflow: "ellipsis",
                                whiteSpace: "nowrap",
                            }}
                            title={status.machineId}
                        >
                            设备码：{status.machineId}
                        </span>
                        <button
                            type="button"
                            onClick={() => void triggerCopy(status.machineId || "", "machine")}
                            style={{
                                flexShrink: 0,
                                padding: "2px 8px",
                                borderRadius: "5px",
                                border: "1px solid rgba(148, 163, 184, 0.22)",
                                background: "transparent",
                                color: "#94a3b8",
                                fontSize: "11px",
                                cursor: "pointer",
                            }}
                        >
                            {copiedKey === "machine" ? "已复制" : "复制"}
                        </button>
                    </div>
                )}
            </div>
        </div>
    );
}

let standaloneLicenseRoot: Root | null = null;

export function mountStandaloneLicenseGate({
    initialStatus,
    onActivated,
}: {
    initialStatus: LicenseStatus;
    onActivated: (status: LicenseStatus) => void | Promise<void>;
}): boolean {
    if (typeof document === "undefined") return false;
    const container = document.getElementById("root");
    if (!container) return false;
    if (!standaloneLicenseRoot) {
        standaloneLicenseRoot = createRoot(container);
    }
    standaloneLicenseRoot.render(
        <React.StrictMode>
            <LicenseActivationScreen initialStatus={initialStatus} onActivated={onActivated} />
        </React.StrictMode>,
    );
    return true;
}

export function unmountStandaloneLicenseGate() {
    if (!standaloneLicenseRoot) return;
    standaloneLicenseRoot.unmount();
    standaloneLicenseRoot = null;
}

/**
 * 商业版运行期授权状态浮标与弹窗：
 * - 开源版（status.required === false）直接返回 null，零界面影响。
 * - 商业版若运行期间卡密过期或被吊销，立即弹出全屏激活拦截页。
 * - 商业版已激活时在左下角提供极低干扰的「授权剩余 X 天」入口，可查看有效期、刷新或解绑换机。
 */
export function LicenseStatusOverlay() {
    const [status, setStatus] = useState<LicenseStatus | null>(null);
    const [modalOpen, setModalOpen] = useState(false);
    const [busy, setBusy] = useState(false);
    const [notice, setNotice] = useState("");
    const [copiedWechat, setCopiedWechat] = useState(false);

    const load = useCallback(async () => {
        try {
            const st = await fetchLicenseStatus();
            setStatus(st);
        } catch {
            // Keep previous state on transient network errors.
        }
    }, []);

    useEffect(() => {
        void load();
        const timer = window.setInterval(() => {
            void load();
        }, 10 * 60 * 1000);
        return () => window.clearInterval(timer);
    }, [load]);

    if (!status || !status.required) return null;

    if (!status.licensed) {
        return (
            <LicenseActivationScreen
                initialStatus={status}
                onActivated={(next) => {
                    setStatus(next);
                    setModalOpen(false);
                }}
            />
        );
    }

    const lowDays = typeof status.remainingDays === "number" && status.remainingDays <= 3;
    const wechatId = (status.wechat || DEFAULT_WECHAT).trim();

    const handleRefresh = async () => {
        setBusy(true);
        setNotice("");
        try {
            const next = await refreshLicense();
            setStatus(next);
            setNotice(next.licensed ? "授权状态已刷新" : next.message || "授权已失效");
        } catch (err) {
            setNotice(err instanceof Error ? err.message : "刷新失败");
        } finally {
            setBusy(false);
        }
    };

    const handleDeactivate = async () => {
        if (!window.confirm("确认解绑当前设备的授权吗？解绑后将退出当前激活状态，可在其他设备重新输入卡密激活。")) {
            return;
        }
        setBusy(true);
        setNotice("");
        try {
            const next = await deactivateLicense();
            setModalOpen(false);
            setStatus(next);
        } catch (err) {
            setNotice(err instanceof Error ? err.message : "解绑失败");
        } finally {
            setBusy(false);
        }
    };

    return (
        <>
            <button
                type="button"
                onClick={() => {
                    setNotice("");
                    setModalOpen(true);
                }}
                title="查看商业版授权状态"
                style={{
                    position: "fixed",
                    left: "12px",
                    bottom: "10px",
                    zIndex: 900,
                    padding: "4px 10px",
                    borderRadius: "999px",
                    fontSize: "11.5px",
                    border: lowDays ? "1px solid rgba(245, 158, 11, 0.45)" : "1px solid rgba(148, 163, 184, 0.22)",
                    background: lowDays ? "rgba(120, 53, 15, 0.82)" : "rgba(15, 23, 42, 0.72)",
                    color: lowDays ? "#fde68a" : "#cbd5e1",
                    backdropFilter: "blur(8px)",
                    cursor: "pointer",
                }}
            >
                {formatPlanLabel(status.plan, status.durationDays)} · 剩 {status.remainingDays ?? 0} 天
            </button>

            {modalOpen && (
                <div
                    onClick={() => setModalOpen(false)}
                    style={{
                        position: "fixed",
                        inset: 0,
                        zIndex: 99998,
                        background: "rgba(2, 6, 23, 0.68)",
                        display: "flex",
                        alignItems: "center",
                        justifyContent: "center",
                        padding: "20px",
                    }}
                >
                    <div
                        onClick={(e) => e.stopPropagation()}
                        style={{
                            width: "100%",
                            maxWidth: "420px",
                            borderRadius: "16px",
                            padding: "22px",
                            background: "#0f172a",
                            border: "1px solid rgba(148, 163, 184, 0.22)",
                            color: "#f1f5f9",
                            boxShadow: "0 20px 56px rgba(0,0,0,0.5)",
                        }}
                    >
                        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: "14px" }}>
                            <strong style={{ fontSize: "16px" }}>CineLoom 授权信息</strong>
                            <button
                                type="button"
                                onClick={() => setModalOpen(false)}
                                style={{
                                    border: "none",
                                    background: "transparent",
                                    color: "#94a3b8",
                                    fontSize: "18px",
                                    cursor: "pointer",
                                }}
                            >
                                ×
                            </button>
                        </div>

                        <div style={{ fontSize: "13px", lineHeight: 1.9, color: "#cbd5e1" }}>
                            <div>套餐类型：{formatPlanLabel(status.plan, status.durationDays)}</div>
                            <div>
                                当前卡密：
                                <span style={{ fontFamily: "monospace", color: "#93c5fd" }}>{status.code || "-"}</span>
                            </div>
                            <div>到期时间：{formatExpiry(status.expiresAt)}（剩余 {status.remainingDays ?? 0} 天）</div>
                            <div>
                                设备指纹：
                                <span style={{ fontFamily: "monospace", fontSize: "12px", color: "#94a3b8" }}>{status.machineId || "-"}</span>
                            </div>
                        </div>

                        <div
                            style={{
                                marginTop: "14px",
                                padding: "10px 12px",
                                borderRadius: "10px",
                                background: "rgba(16, 185, 129, 0.08)",
                                border: "1px solid rgba(16, 185, 129, 0.24)",
                                display: "flex",
                                alignItems: "center",
                                justifyContent: "space-between",
                                fontSize: "12.5px",
                            }}
                        >
                            <span>
                                续费 / 售后微信：<strong style={{ color: "#34d399", fontFamily: "monospace" }}>{wechatId}</strong>
                            </span>
                            <button
                                type="button"
                                onClick={() => {
                                    void copyText(wechatId).then((ok) => {
                                        if (ok) {
                                            setCopiedWechat(true);
                                            window.setTimeout(() => setCopiedWechat(false), 2000);
                                        }
                                    });
                                }}
                                style={{
                                    padding: "4px 8px",
                                    borderRadius: "6px",
                                    border: "1px solid rgba(52, 211, 153, 0.4)",
                                    background: "transparent",
                                    color: "#6ee7b7",
                                    fontSize: "11.5px",
                                    cursor: "pointer",
                                }}
                            >
                                {copiedWechat ? "已复制" : "复制"}
                            </button>
                        </div>

                        {notice && (
                            <div style={{ marginTop: "10px", fontSize: "12.5px", color: "#93c5fd" }}>{notice}</div>
                        )}

                        <div style={{ display: "flex", gap: "10px", marginTop: "16px" }}>
                            <button
                                type="button"
                                disabled={busy}
                                onClick={() => void handleRefresh()}
                                style={{
                                    flex: 1,
                                    padding: "9px 12px",
                                    borderRadius: "8px",
                                    border: "1px solid rgba(148, 163, 184, 0.28)",
                                    background: "rgba(30, 41, 59, 0.9)",
                                    color: "#f8fafc",
                                    fontSize: "13px",
                                    cursor: busy ? "not-allowed" : "pointer",
                                }}
                            >
                                刷新授权
                            </button>
                            <button
                                type="button"
                                disabled={busy}
                                onClick={() => void handleDeactivate()}
                                style={{
                                    flex: 1,
                                    padding: "9px 12px",
                                    borderRadius: "8px",
                                    border: "1px solid rgba(239, 68, 68, 0.35)",
                                    background: "rgba(239, 68, 68, 0.12)",
                                    color: "#fca5a5",
                                    fontSize: "13px",
                                    cursor: busy ? "not-allowed" : "pointer",
                                }}
                            >
                                解绑换机
                            </button>
                        </div>
                    </div>
                </div>
            )}
        </>
    );
}
