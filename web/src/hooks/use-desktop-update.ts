import { useEffect, useState } from "react";

import { App } from "antd";
import { readUpdatePreferences, DESKTOP_UPDATE_CHECK_INTERVAL_MS, getSharedDesktopUpdateController, type DesktopUpdateController, type DesktopUpdateSnapshot } from "@/services/desktop-update";

let notified: string | undefined;
export function useDesktopUpdateBootstrap(controller: DesktopUpdateController = getSharedDesktopUpdateController()) {
    const { message } = App.useApp();
    useEffect(() => {
        const unsubscribe = controller.subscribe(({ state }) => {
            if (state.status === "ready" && readUpdatePreferences().notify && notified !== state.latestVersion) {
                notified = state.latestVersion;
                message.info("新版 CineLoom 已下载，请在任务完成后点击侧栏安装更新。");
            }
        });
        void controller.start();
        const id = window.setInterval(() => void controller.check(true), DESKTOP_UPDATE_CHECK_INTERVAL_MS);
        return () => { unsubscribe(); window.clearInterval(id); };
    }, [controller, message]);
}

export function useDesktopUpdate(controller: DesktopUpdateController = getSharedDesktopUpdateController()) {
    const [snapshot, setSnapshot] = useState<DesktopUpdateSnapshot>(() => controller.getSnapshot());

    useEffect(() => {
        const unsubscribe = controller.subscribe(setSnapshot);
        void controller.start();
        return unsubscribe;
    }, [controller]);

    return {
        snapshot,
        state: snapshot.state,
        persistBusy: snapshot.persistBusy,
        actionBusy: snapshot.actionBusy,
        canForceInstall: snapshot.canForceInstall,
        runtime: snapshot.runtime,
        check: controller.check,
        download: controller.download,
        install: controller.install,
        forceInstall: controller.forceInstall,
        downloadAndInstall: controller.downloadAndInstall,
        retry: controller.retry,
    };
}
