import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { HomeDashboard } from "@/pages/home/home-dashboard";
import {
    createServicePresetChannel, modelServiceConnectionChoices, partnerServicePresets, servicePresetFor, standardServicePresets,
} from "@/lib/model-service-presets";
import { applyPartnerCatalogMetadata, clearDynamicPartnerModulesForTest, syncBuiltinPresetFromModule } from "@/lib/builtin-service-presets";
import type { ModelProtocolDefinition } from "@/lib/model-protocols";

test("homepage names the assistant cineloom agent and preserves its entry route", () => {
    const markup = renderToStaticMarkup(<MemoryRouter><HomeDashboard projects={[]} loading={false} /></MemoryRouter>);
    expect(markup).toContain('href="/canvas?mode=new&amp;start=agent"');
    expect(markup).toContain("<strong>cineloom agent</strong>");
    expect(markup).not.toContain("Beef Agent");
});

test("add-service choices hide the named partners without removing their saved channel support", () => {
    const at = Date.parse("2026-11-21T12:00:00+08:00");
    try {
        applyPartnerCatalogMetadata([{ id: "beeftv-plugin-infistar", presetId: "infistar", name: "无限星河 AI", live: true, installed: true, enabled: true }], { complete: false });
        syncBuiltinPresetFromModule("beeftv-plugin-infistar", { BUILTIN_SERVICE_PRESET: {
            id: "infistar", name: "无限星河 AI", baseUrl: "https://infistar.example.test", protocolPrefixes: ["infistar-"],
            models: [], buildChannel: () => ({ models: [], modelProfiles: [] }), upgradeProfile: (p: unknown) => p,
        } });
        const known = partnerServicePresets(undefined, at).map(({ id }) => id);
        expect(known).toContain("infistar");
        expect(known).toContain("ysdui");
        const plugins = ["infistar-example", "ysdui-example", "ll2-example", "other-example"].map((value) => ({
            value, label: value, enabled: true, module: true, capability: "text",
            create: "/chat/completions", contentType: "json", media: "text",
            presets: [{ id: value, label: value, baseUrl: "https://example.test" }],
        } as ModelProtocolDefinition));
        const choices = modelServiceConnectionChoices(plugins, at);
        const listed = choices.partners.map(({ id }) => id);
        expect(listed).not.toContain("infistar");
        expect(listed).not.toContain("ysdui");
        expect(listed).toContain("ll2");
        expect(choices.vendors.map(({ id }) => id)).toEqual(["ll2-example", "other-example"]);
        expect(choices.plugins.map(({ value }) => value)).toEqual(["ll2-example", "other-example"]);
        expect(standardServicePresets().map(({ id }) => id)).toEqual(["compatible", "openai", "gemini", "ark"]);
        for (const id of ["infistar", "ysdui"]) expect(servicePresetFor(createServicePresetChannel(id, id))).toBe(id);
    } finally {
        clearDynamicPartnerModulesForTest();
    }
});
