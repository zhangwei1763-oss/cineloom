import { Popover } from "antd";
import { Check, ChevronDown } from "lucide-react";
import { useMemo, useState } from "react";
import { ModelProviderMenu, modelMenuSurface } from "@/components/model-provider-menu";
import { assistantModelOptions, resolveAssistantModel } from "@/lib/assistant-model";
import { canvasThemes, type CanvasTheme } from "@/lib/canvas-theme";
import { groupModelsByDisplayName, type DisplayModelGroup } from "@/lib/model-selection";
import { filterVisibleModels, isModelPinned } from "@/lib/user-model-preferences";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { modelDisplayName, resolveModelChannel, useConfigStore } from "@/stores/use-config-store";
import { useCreationPreferencesStore } from "@/stores/use-creation-preferences-store";

export function CanvasAssistantModelPicker({ busy }: { busy: boolean }) {
    const [open, setOpen] = useState(false);
    const rawTheme = useActiveTheme();
    const theme = (canvasThemes[rawTheme as keyof typeof canvasThemes] ?? canvasThemes.dark) as CanvasTheme;
    const config = useConfigStore((state) => state.config);
    const selected = resolveAssistantModel(config);
    const allOptions = useMemo(() => assistantModelOptions(config), [config]);
    const visibleOptions = useMemo(
        () => filterVisibleModels(config, allOptions, selected),
        [allOptions, config, selected],
    );
    const optionGroups = useMemo(() => (
        config.channels
            .map((channel) => {
                const models = visibleOptions.filter((model) => resolveModelChannel(config, model).id === channel.id);
                return {
                    key: channel.id,
                    label: channel.name || "未命名渠道",
                    models: groupModelsByDisplayName(config, models),
                };
            })
            .filter((group) => group.models.length > 0)
    ), [config, visibleOptions]);
    const pinnedModelGroups = useMemo(() => {
        const pinned: DisplayModelGroup[] = [];
        for (const group of optionGroups) {
            for (const modelGroup of group.models) {
                if (modelGroup.models.some((modelKey) => isModelPinned(config, modelKey))) {
                    pinned.push(modelGroup);
                }
            }
        }
        return pinned;
    }, [config, optionGroups]);

    const setModel = (value: string) => {
        const latest = useConfigStore.getState().config;
        if (!busy && assistantModelOptions(latest).includes(value)) {
            const channelId = resolveModelChannel(latest, value).id;
            if (channelId) {
                useCreationPreferencesStore.getState().rememberModelProvider("assistant", channelId);
            }
            useConfigStore.getState().updateConfig("assistantModel", value);
        }
    };

    const selectedLabel = selected ? modelDisplayName(config, selected) : (visibleOptions.length ? "选择助手模型" : "暂无可用模型");
    const selectedTitle = selected ? `${modelDisplayName(config, selected)} · ${resolveModelChannel(config, selected).name}` : selectedLabel;
    const disabled = busy || visibleOptions.length === 0;

    return (
        <Popover
            trigger="click"
            placement="topLeft"
            open={open && !disabled}
            onOpenChange={(next) => !disabled && setOpen(next)}
            arrow={false}
            styles={{ container: modelMenuSurface(theme) }}
            content={
                <div className="w-[244px]" data-canvas-keyboard-scope onKeyDown={(event) => event.stopPropagation()}>
                    {optionGroups.length > 0 ? (
                        <ModelProviderMenu
                            groups={optionGroups}
                            pinnedModels={pinnedModelGroups}
                            current={selected}
                            capability="text"
                            preferenceKey="assistant"
                            theme={theme}
                            renderOption={(modelGroup, scope) => {
                                const targetModel = modelGroup.models.includes(selected) ? selected : modelGroup.models[0]!;
                                const isSelected = modelGroup.models.includes(selected);
                                const channelName = resolveModelChannel(config, targetModel).name || "";
                                const title = channelName ? `${modelGroup.label} · ${channelName}` : modelGroup.label;
                                return (
                                    <button
                                        key={`${scope || "provider"}:${modelGroup.key}:${targetModel}`}
                                        type="button"
                                        role="option"
                                        aria-selected={isSelected}
                                        className="provider-model-menu-row"
                                        title={title}
                                        onClick={() => {
                                            setModel(targetModel);
                                            setOpen(false);
                                        }}
                                    >
                                        <span className="truncate">{modelGroup.label}</span>
                                        {isSelected ? <Check aria-hidden="true" /> : null}
                                    </button>
                                );
                            }}
                        />
                    ) : (
                        <div className="px-2 py-2 text-xs text-foreground/55">暂无可用模型</div>
                    )}
                </div>
            }
        >
            <button
                type="button"
                className="canvas-assistant-model inline-flex max-w-[180px] items-center gap-1 rounded px-1.5 py-0.5 text-xs text-foreground/80 transition-colors hover:bg-foreground/[.06] disabled:cursor-not-allowed disabled:opacity-50"
                aria-label="助手模型"
                title={selectedTitle}
                disabled={disabled}
            >
                <span className="truncate">{selectedLabel}</span>
                <ChevronDown size={12} className="shrink-0 opacity-60" aria-hidden="true" />
            </button>
        </Popover>
    );
}
