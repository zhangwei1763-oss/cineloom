import { expect, test } from "bun:test";
import { applyFetchedChannelModelCatalog, localBridgeProvider } from "../src/lib/channel-model-catalog";
import { createModelChannel } from "../src/stores/use-config-store";

for (const [provider, port] of [["codex", 18624], ["antigravity", 18625]] as const) {
    test(provider + " replaces a managed catalog only on complete responses", () => {
        const channel = createModelChannel({ id: "local-" + provider, baseUrl: "http://127.0.0.1:" + port + "/v1", models: ["obsolete"] });
        expect(localBridgeProvider(channel)).toBe(provider);
        expect(localBridgeProvider({ ...channel, baseUrl: "https://example.invalid" })).toBeUndefined();
        const result = { models: ["new", "new"], catalog: [], bridgeProfiles: [{ model: "new", capability: "text" as const, protocol: "chat-completion" as const }] };
        expect(applyFetchedChannelModelCatalog(channel, result).models).toEqual(["new"]);
        expect(applyFetchedChannelModelCatalog(channel, { ...result, models: [] })).toBe(channel);
        expect(applyFetchedChannelModelCatalog(channel, { ...result, bridgeProfiles: [] })).toBe(channel);
    });
}
