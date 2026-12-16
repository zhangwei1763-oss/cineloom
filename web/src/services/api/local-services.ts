import type { ModelChannel } from "@/stores/use-config-store";
import { http } from "@/services/api/request";

export function getLocalBridgeCatalog(provider: "codex" | "antigravity", signal: AbortSignal) {
    return http.post<Required<Pick<ModelChannel, "models" | "modelProfiles">>>(
        `/local-services/bridge-catalog/${provider}`, {}, { signal, timeout: 85_000 },
    );
}

export const LOCAL_SERVICES_STATUS_QUERY_KEY = ["local-services-status"] as const;

export type LocalServiceId = "muse2api" | "indextts2";

export type LocalServiceState =
    | "stopped"
    | "starting"
    | "running"
    | "external"
    | "error"
    | "unconfigured"
    | "port_conflict";

export type LocalServiceStatus = {
    portableMode?: boolean;
    portableUrl?: string;
    portableDir?: string;
    id: LocalServiceId;
    label: string;
    state: LocalServiceState;
    owned: boolean;
    autoStart: boolean;
    port: number;
    cdpPort?: number;
    baseUrl: string;
    adminUrl?: string;
    serviceDir: string;
    pythonPath: string;
    modelDir?: string;
    profileRoot?: string;
    weightsReady?: boolean;
    modelLoaded?: boolean;
    modelLoading?: boolean;
    device?: string;
    hardware?: string;
    voicesDirSynced?: boolean;
    pid?: number;
    lastError?: string;
    warning?: string;
};

export type LocalServiceConfigItem = {
    autoStart: boolean;
    port: number;
    cdpPort?: number;
    serviceDir: string;
    pythonPath: string;
    modelDir?: string;
    profileRoot?: string;
};

export type LocalServicesConfig = {
    version: number;
    muse2api: LocalServiceConfigItem;
    indextts2: LocalServiceConfigItem;
};

export type LocalServicesSnapshot = {
    services: LocalServiceStatus[];
    config: LocalServicesConfig;
};

export type LocalServiceConfigPatch = {
    muse2api?: Partial<LocalServiceConfigItem>;
    indextts2?: Partial<LocalServiceConfigItem> & { portableDir?: string };
};

export function getLocalServicesStatus(signal?: AbortSignal): Promise<LocalServicesSnapshot> {
    return http.get<LocalServicesSnapshot>("/local-services/status", { signal, timeout: 10_000 });
}

export async function updateLocalServicesConfig(patch: LocalServiceConfigPatch): Promise<LocalServicesConfig> {
    const res = await http.put<{ config: LocalServicesConfig }>("/local-services/config", patch);
    return res.config;
}

export function startLocalService(id: LocalServiceId): Promise<LocalServicesSnapshot> {
    return http.post<LocalServicesSnapshot>(`/local-services/${encodeURIComponent(id)}/start`, {}, { timeout: 35_000 });
}

export function stopLocalService(id: LocalServiceId): Promise<LocalServicesSnapshot> {
    return http.post<LocalServicesSnapshot>(`/local-services/${encodeURIComponent(id)}/stop`, {}, { timeout: 15_000 });
}

export function restartLocalService(id: LocalServiceId): Promise<LocalServicesSnapshot> {
    return http.post<LocalServicesSnapshot>(`/local-services/${encodeURIComponent(id)}/restart`, {}, { timeout: 40_000 });
}

export async function getLocalServiceLogs(id: LocalServiceId): Promise<string> {
    const res = await http.get<{ logs: string }>(`/local-services/${encodeURIComponent(id)}/logs`);
    return res.logs || "";
}

export type MuseAccount = {
    id: string;
    label: string;
    enabled: boolean;
    ok: boolean | null;
    essential_ok: boolean | null;
    expires_at: number;
    quota?: { found: boolean; weekly_used_pct?: number; extra_left?: string };
};

export type MuseLoginStatus = {
    status: "idle" | "opening" | "waiting_login" | "uploading" | "succeeded" | "failed" | "cancelled";
    message?: string;
};

type MuseActionResult = { ok?: boolean; count?: number; incomplete?: boolean; status?: string };
const museRoot = "/local-services/muse2api";
const museAccountPath = (id: string) => `${museRoot}/accounts/${encodeURIComponent(id)}`;
const museActionOptions = { timeout: 120_000 };

export const listMuseAccounts = (signal?: AbortSignal) => http.get<{ accounts: MuseAccount[] }>(`${museRoot}/accounts`, { signal });
export const importMuseAccount = (label: string, credential: string) => http.post<MuseActionResult>(`${museRoot}/accounts`, { label, credential });
export const testMuseAccount = (id: string) => http.post<MuseActionResult>(`${museAccountPath(id)}/test`, {}, museActionOptions);
export const deleteMuseAccount = (id: string) => http.delete<MuseActionResult>(museAccountPath(id));
export const keepaliveMuseAccounts = () => http.post<MuseActionResult>(`${museRoot}/keepalive`, {}, museActionOptions);
export const startMuseLogin = (label: string) => http.post<MuseLoginStatus>(`${museRoot}/popup-login`, { label });
export const getMuseLogin = (signal?: AbortSignal) => http.get<MuseLoginStatus>(`${museRoot}/popup-login`, { signal });
export const cancelMuseLogin = () => http.post<MuseLoginStatus>(`${museRoot}/popup-login/cancel`, {});

export type LocalCodexConnectResult = {
    channelId: string;
    name: string;
    baseUrl: string;
    models: string[];
    defaultModel: string;
    alreadyConnected: boolean;
};

export function connectLocalCodex(): Promise<LocalCodexConnectResult> {
    return http.post<LocalCodexConnectResult>("/local-services/codex/connect", {}, { timeout: 35_000 });
}

export type LocalAntigravityConnectResult = {
    models: string[];
    imageReviewModels: string[];
    alreadyConnected: boolean;
};

export function connectLocalAntigravity(): Promise<LocalAntigravityConnectResult> {
    return http.post<LocalAntigravityConnectResult>("/local-services/antigravity/connect", {}, { timeout: 42_000 });
}

export const INDEX_TTS_INSTALL_QUERY_KEY = ["indextts2-install-status"] as const;

export type IndexTTSInstallStatus = {
    status: "idle" | "preparing" | "downloading_runtime" | "installing_deps" | "downloading_weights" | "starting" | "succeeded" | "failed" | "cancelled";
    phase?: string;
    message?: string;
    currentFile?: string;
    completedFiles?: number;
    totalFiles?: number;
    completedBytes?: number;
    totalBytes?: number;
    percent?: number;
    error?: string;
};

export function isIndexTTSInstallActive(state?: IndexTTSInstallStatus): boolean {
    return (
        state?.status === "preparing" ||
        state?.status === "downloading_runtime" ||
        state?.status === "installing_deps" ||
        state?.status === "downloading_weights" ||
        state?.status === "starting"
    );
}

export function getIndexTTSInstallStatus(signal?: AbortSignal): Promise<IndexTTSInstallStatus> {
    return http.get<IndexTTSInstallStatus>("/local-services/indextts2/install", { signal, timeout: 10_000 });
}

export function startIndexTTSInstall(): Promise<IndexTTSInstallStatus> {
    return http.post<IndexTTSInstallStatus>("/local-services/indextts2/install", {}, { timeout: 15_000 });
}

export function cancelIndexTTSInstall(): Promise<IndexTTSInstallStatus> {
    return http.post<IndexTTSInstallStatus>("/local-services/indextts2/install/cancel", {}, { timeout: 10_000 });
}

export const MUSE_INSTALL_QUERY_KEY = ["muse2api-install-status"] as const;

export type MuseInstallStatus = {
    status: "idle" | "downloading_runtime" | "installing_deps" | "starting" | "succeeded" | "failed" | "cancelled";
    phase?: string;
    message?: string;
    currentFile?: string;
    completedBytes?: number;
    totalBytes?: number;
    percent?: number;
    error?: string;
};

export function isMuseInstallActive(state?: MuseInstallStatus): boolean {
    return (
        state?.status === "downloading_runtime" ||
        state?.status === "installing_deps" ||
        state?.status === "starting"
    );
}

export function getMuseInstallStatus(signal?: AbortSignal): Promise<MuseInstallStatus> {
    return http.get<MuseInstallStatus>("/local-services/muse2api/install", { signal, timeout: 10_000 });
}

export function startMuseInstall(): Promise<MuseInstallStatus> {
    return http.post<MuseInstallStatus>("/local-services/muse2api/install", {}, { timeout: 15_000 });
}

export function cancelMuseInstall(): Promise<MuseInstallStatus> {
    return http.post<MuseInstallStatus>("/local-services/muse2api/install/cancel", {}, { timeout: 10_000 });
}
