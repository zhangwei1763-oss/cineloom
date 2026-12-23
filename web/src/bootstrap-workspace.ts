import { bootstrapDesktopRuntime } from "@/services/desktop-runtime";
import { fetchLicenseStatus, type LicenseStatus } from "@/services/api/license";
import { appPathname } from "@/lib/app-routing";
import { isEmbeddedRuntime } from "@/lib/embedded-runtime";
import { setWorkspaceStorageScope } from "@/lib/user-scope";
import { getWorkspaceBootstrap, type WorkspaceBootstrapPayload } from "@/services/api/workspace";
import {
    beginStartupDiagnosticsScope,
    initializeClientDiagnostics,
    promoteStartupDiagnosticsScope,
} from "@/services/diagnostics/client-diagnostics";
import {
    clearWorkspaceStartupFailure,
    getDesktopBootSnapshot,
    isIsolatedDevReproPath,
    recordWorkspaceStartupFailure,
    setPrimedWorkspaceBootstrap,
    subscribeDesktopBootSnapshot,
} from "@/services/workspace-startup-state";

class LicenseGateError extends Error {
    readonly licenseStatus: LicenseStatus;
    constructor(status: LicenseStatus) {
        super(status.message || "需要激活卡密");
        this.name = "LicenseGateError";
        this.licenseStatus = status;
    }
}

export async function ensureWorkspaceStorageHydrated(options?: { retry?: boolean }): Promise<WorkspaceBootstrapPayload> {
    await bootstrapDesktopRuntime(options?.retry ? { retry: true } : undefined);
    try {
        const licenseStatus = await fetchLicenseStatus();
        if (licenseStatus.required && !licenseStatus.licensed) {
            throw new LicenseGateError(licenseStatus);
        }
    } catch (err) {
        if (err instanceof LicenseGateError) throw err;
    }
    const payload = await getWorkspaceBootstrap();
    // Store modules automatically hydrate on import. Select this document's
    // durable workspace before they can read another window's last scope.
    setWorkspaceStorageScope(payload.workspace.id);
    promoteStartupDiagnosticsScope(payload.user?.id || payload.workspace.id);
    const [{ useCanvasStore }, { hydrateLocalCanvasProjectsFromBackend }] = await Promise.all([
        import("@/stores/canvas/use-canvas-store"),
        import("@/services/local-workspace-repository"),
    ]);
    // 浏览器缓存晚于后端读入完成时，会用旧连接数组盖掉刚合并的画布。
    await useCanvasStore.persist.rehydrate();
    if (!isEmbeddedRuntime()) await hydrateLocalCanvasProjectsFromBackend();
    clearWorkspaceStartupFailure();
    return payload;
}

async function mountWorkspaceApplication() {
    const { bootstrapAppearance } = await import("@/services/appearance-bootstrap");
    await bootstrapAppearance().catch(() => console.warn("外观初始化未完成，继续打开工作区"));
    await import("./application");
}

export async function startApplication() {
    setPrimedWorkspaceBootstrap(null);
    beginStartupDiagnosticsScope();
    initializeClientDiagnostics();

    if (Boolean(import.meta.env?.DEV) && typeof window !== "undefined" && isIsolatedDevReproPath(appPathname())) {
        await mountWorkspaceApplication();
        return;
    }

    let settled = false;
    let progressMounted = false;
    let stopBootProgress = () => {};
    if (!isEmbeddedRuntime() && typeof document !== "undefined" && document.getElementById("root")) {
        const maybeShowProgress = () => {
            if (settled || progressMounted || getDesktopBootSnapshot().state !== "starting") return;
            progressMounted = true;
            void import("./mount-startup-error").then(({ mountStandaloneStartupProgress }) => {
                if (!settled) mountStandaloneStartupProgress();
            });
        };
        stopBootProgress = subscribeDesktopBootSnapshot(maybeShowProgress);
        maybeShowProgress();
    }

    try {
        const payload = await ensureWorkspaceStorageHydrated();
        settled = true;
        stopBootProgress();
        if (progressMounted) {
            const { unmountStandaloneStartupError } = await import("./mount-startup-error");
            unmountStandaloneStartupError();
        }
        setPrimedWorkspaceBootstrap(payload);
    } catch (error) {
        settled = true;
        stopBootProgress();
        if (progressMounted) {
            const { unmountStandaloneStartupError } = await import("./mount-startup-error");
            unmountStandaloneStartupError();
            progressMounted = false;
        }
        if (error instanceof LicenseGateError && typeof document !== "undefined" && document.getElementById("root")) {
            const { mountStandaloneLicenseGate, unmountStandaloneLicenseGate } = await import("@/components/license/license-gate");
            mountStandaloneLicenseGate({
                initialStatus: error.licenseStatus,
                onActivated: async () => {
                    unmountStandaloneLicenseGate();
                    const payload = await ensureWorkspaceStorageHydrated({ retry: true });
                    setPrimedWorkspaceBootstrap(payload);
                    await mountWorkspaceApplication();
                },
            });
            return;
        }
        if (isEmbeddedRuntime()) throw error;
        const failure = recordWorkspaceStartupFailure(error);
        if (typeof document !== "undefined" && document.getElementById("root")) {
            const { mountStandaloneStartupError, unmountStandaloneStartupError } = await import("./mount-startup-error");
            mountStandaloneStartupError({
                initialFailure: failure,
                onRetryBootstrap: async () => {
                    const payload = await ensureWorkspaceStorageHydrated({ retry: true });
                    setPrimedWorkspaceBootstrap(payload);
                    unmountStandaloneStartupError();
                    await mountWorkspaceApplication();
                },
            });
        }
        return;
    }

    await mountWorkspaceApplication();
}
