import axios from "axios";

import { apiClient } from "@/services/api/request";

export type LicenseStatus = {
    required: boolean;
    licensed: boolean;
    code?: string;
    plan?: string;
    durationDays?: number;
    expiresAt?: number;
    remainingDays?: number;
    offlineGrace?: boolean;
    machineId?: string;
    reason?: string;
    message?: string;
    wechat?: string;
    purchaseUrl?: string;
};

function extractLicenseError(error: unknown, fallback: string): string {
    if (axios.isAxiosError(error)) {
        const data = error.response?.data as { error?: string; msg?: string } | undefined;
        if (data?.error && typeof data.error === "string") return data.error;
        if (data?.msg && typeof data.msg === "string") return data.msg;
    }
    if (error instanceof Error && error.message) return error.message;
    return fallback;
}

export async function fetchLicenseStatus(): Promise<LicenseStatus> {
    const res = await apiClient.get<LicenseStatus>("/license/status", { timeout: 15_000 });
    return res.data;
}

export async function activateLicense(code: string): Promise<LicenseStatus> {
    try {
        const res = await apiClient.post<LicenseStatus>("/license/activate", { code: code.trim().toUpperCase() }, { timeout: 15_000 });
        return res.data;
    } catch (error) {
        throw new Error(extractLicenseError(error, "激活失败，请检查卡密或网络连接"));
    }
}

export async function refreshLicense(): Promise<LicenseStatus> {
    try {
        const res = await apiClient.post<LicenseStatus>("/license/refresh", {}, { timeout: 15_000 });
        return res.data;
    } catch (error) {
        throw new Error(extractLicenseError(error, "联网验证失败，请稍后重试"));
    }
}

export async function deactivateLicense(): Promise<LicenseStatus> {
    try {
        const res = await apiClient.post<LicenseStatus>("/license/deactivate", {}, { timeout: 15_000 });
        return res.data;
    } catch (error) {
        throw new Error(extractLicenseError(error, "解绑失败，请稍后重试"));
    }
}
