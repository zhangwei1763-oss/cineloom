import { afterEach, describe, expect, spyOn, test } from "bun:test";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App } from "antd";
import { renderToStaticMarkup } from "react-dom/server";

import {
    getMuseAccountStateLabel,
    isMuseAccountUsable,
    isMuseLoginActive,
    MuseAccountModal,
} from "@/components/local-muse/muse-account-modal";
import {
    cancelMuseLogin,
    deleteMuseAccount,
    getMuseLogin,
    importMuseAccount,
    keepaliveMuseAccounts,
    listMuseAccounts,
    startMuseLogin,
    testMuseAccount,
    type MuseAccount,
} from "@/services/api/local-services";
import { http } from "@/services/api/request";

describe("MuseAccountModal & local Muse account APIs", () => {
    const spies: Array<{ mockRestore: () => void }> = [];

    afterEach(() => {
        while (spies.length) {
            spies.pop()?.mockRestore();
        }
    });

    test("evaluates account usability and login active state accurately", () => {
        const future = Math.floor(Date.now() / 1000) + 3600;
        const past = Math.floor(Date.now() / 1000) - 3600;
        const active: MuseAccount = {
            id: "acc-1",
            label: "主力号",
            enabled: true,
            ok: true,
            essential_ok: true,
            expires_at: future,
        };
        expect(isMuseAccountUsable(active)).toBe(true);
        expect(getMuseAccountStateLabel(active)).toBe("可用");

        expect(getMuseAccountStateLabel({ ...active, enabled: false })).toBe("已停用");
        expect(getMuseAccountStateLabel({ ...active, expires_at: past })).toBe("已过期");
        expect(getMuseAccountStateLabel({ ...active, ok: false })).toBe("需重新登录");
        expect(getMuseAccountStateLabel({ ...active, ok: null })).toBe("待测试");

        expect(isMuseLoginActive({ status: "opening" })).toBe(true);
        expect(isMuseLoginActive({ status: "waiting_login" })).toBe(true);
        expect(isMuseLoginActive({ status: "uploading" })).toBe(true);
        expect(isMuseLoginActive({ status: "succeeded" })).toBe(false);
        expect(isMuseLoginActive({ status: "idle" })).toBe(false);
    });

    test("calls expected desktop local-services Muse account endpoints", async () => {
        const getSpy = spyOn(http, "get").mockResolvedValue({ accounts: [] } as never);
        const postSpy = spyOn(http, "post").mockResolvedValue({ status: "opening" } as never);
        const delSpy = spyOn(http, "delete").mockResolvedValue({ ok: true } as never);
        spies.push(getSpy, postSpy, delSpy);

        await listMuseAccounts();
        expect(getSpy).toHaveBeenCalledWith("/local-services/muse2api/accounts", { signal: undefined });

        await importMuseAccount("工作室", "hatch_sess=abc");
        expect(postSpy).toHaveBeenCalledWith("/local-services/muse2api/accounts", {
            label: "工作室",
            credential: "hatch_sess=abc",
        });

        await testMuseAccount("acc/1");
        expect(postSpy).toHaveBeenCalledWith("/local-services/muse2api/accounts/acc%2F1/test", {}, { timeout: 120_000 });

        await deleteMuseAccount("acc-1");
        expect(delSpy).toHaveBeenCalledWith("/local-services/muse2api/accounts/acc-1");

        await keepaliveMuseAccounts();
        expect(postSpy).toHaveBeenCalledWith("/local-services/muse2api/keepalive", {}, { timeout: 120_000 });

        await startMuseLogin("小号");
        expect(postSpy).toHaveBeenCalledWith("/local-services/muse2api/popup-login", { label: "小号" });

        await getMuseLogin();
        expect(getSpy).toHaveBeenCalledWith("/local-services/muse2api/popup-login", { signal: undefined });

        await cancelMuseLogin();
        expect(postSpy).toHaveBeenCalledWith("/local-services/muse2api/popup-login/cancel", {});
    });

    test("renders modal shell cleanly without throwing when closed", () => {
        const client = new QueryClient();
        const html = renderToStaticMarkup(
            <QueryClientProvider client={client}>
                <App>
                    <MuseAccountModal open={false} onClose={() => {}} />
                </App>
            </QueryClientProvider>,
        );
        expect(typeof html).toBe("string");
    });
});
