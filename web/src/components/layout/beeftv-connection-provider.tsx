import { createContext, useContext, useMemo, type ReactNode } from "react";

import { shouldRefreshBeefTVCatalog } from "@/lib/managed-beeftv-catalog";
import type { BeefTVConnectionSummary } from "@/services/api/beeftv-connection";

const DISCONNECTED_SUMMARY: BeefTVConnectionSummary = {
    state: "disconnected",
    hasCredential: false,
};

type ConnectionContextValue = {
    connection: BeefTVConnectionSummary | null;
    busy: boolean;
    loading: boolean;
    syncing: boolean;
    catalogConfigRevision: number;
    balanceRefreshFailed: boolean;
    catalogSyncFailed: boolean;
    connect: () => Promise<void>;
    cancel: () => Promise<void>;
    disconnect: () => Promise<void>;
    refresh: () => Promise<void>;
    refreshBalance: () => Promise<void>;
    noteCatalogConfigRevision: (revision: number) => void;
    getMutationSeq: () => number;
    applySummary: (summary: BeefTVConnectionSummary) => void;
    applyBalanceCnyIfCurrent: (expectedSeq: number, balanceCny: string) => boolean;
    retryCatalog: () => Promise<void>;
    openAccount: () => Promise<void>;
};

const BeefTVConnectionContext = createContext<ConnectionContextValue | null>(null);

export function BeefTVConnectionProvider({ children }: { children: ReactNode }) {
    const value = useMemo<ConnectionContextValue>(() => ({
        connection: DISCONNECTED_SUMMARY,
        busy: false,
        loading: false,
        syncing: false,
        catalogConfigRevision: 0,
        balanceRefreshFailed: false,
        catalogSyncFailed: false,
        connect: async () => undefined,
        cancel: async () => undefined,
        disconnect: async () => undefined,
        refresh: async () => undefined,
        refreshBalance: async () => undefined,
        noteCatalogConfigRevision: () => undefined,
        getMutationSeq: () => 0,
        applySummary: () => undefined,
        applyBalanceCnyIfCurrent: () => false,
        retryCatalog: async () => undefined,
        openAccount: async () => undefined,
    }), []);
    return <BeefTVConnectionContext.Provider value={value}>{children}</BeefTVConnectionContext.Provider>;
}

export function useBeefTVConnection() {
    const connection = useContext(BeefTVConnectionContext);
    if (!connection) throw new Error("BeefTVConnectionProvider is required");
    return connection;
}

export function useOptionalBeefTVConnection() {
    return useContext(BeefTVConnectionContext);
}

function validCatalogRevision(value: unknown) {
    return typeof value === "number" && Number.isSafeInteger(value) && value > 0 ? value : 0;
}

export function shouldSyncManagedBeefTVRevision(
    previousState: string | undefined,
    summary: Pick<BeefTVConnectionSummary, "state" | "catalogConfigRevision">,
    appliedCatalogRevision: number | null,
    initialHydratedRevision: number,
) {
    const nextRevision = validCatalogRevision(summary.catalogConfigRevision);
    if (summary.state === "connected") {
        if (appliedCatalogRevision === null) {
            if (previousState && previousState !== "connected") return true;
            return nextRevision > initialHydratedRevision;
        }
        if (nextRevision > appliedCatalogRevision) {
            return true;
        }
    }
    return shouldRefreshBeefTVCatalog(previousState, summary.state);
}
