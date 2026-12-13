import { App, Button, InputNumber, Slider } from "antd";
import { useEffect, useState } from "react";
import { http } from "@/services/api/request";

type Setting = { limit: number; locked: boolean };
const endpoint = "/workspace/task-concurrency";

export function TaskConcurrencyRow() {
    const { message } = App.useApp();
    const [setting, setSetting] = useState<Setting>();
    const [limit, setLimit] = useState(4);
    const [saving, setSaving] = useState(false);
    useEffect(() => {
        const abort = new AbortController();
        http.get<Setting>(endpoint, { signal: abort.signal })
            .then((s) => {
                if (!abort.signal.aborted) {
                    setSetting(s);
                    setLimit(s.limit);
                }
            })
            .catch(() => setSetting(undefined));
        return () => abort.abort();
    }, []);
    if (!setting) return null;
    async function save() {
        setSaving(true);
        try {
            const saved = await http.put<Setting>(endpoint, { limit });
            setSetting(saved);
            setLimit(saved.limit);
            message.success("并发设置已更新");
        } catch {
            message.error("保存失败，请检查本地工作区连接");
        } finally {
            setSaving(false);
        }
    }
    return (
        <div className="account-setting-row">
            <div>
                <h3>同时生成任务数</h3>
                <p>{setting.locked ? "由环境变量指定" : "调整后影响后续排队任务，不中断正在生成的任务。渠道限制仍有效。"}</p>
            </div>
            {setting.locked ? (
                setting.limit
            ) : (
                <div className="flex items-center gap-2">
                    <Slider aria-label="并发上限" style={{ width: 100 }} min={1} max={100} value={limit} disabled={saving} onChange={setLimit} />
                    <InputNumber aria-label="同时生成任务数" min={1} max={100} precision={0} value={limit} disabled={saving} onChange={(n) => setLimit(n ?? setting.limit)} />
                    <Button loading={saving} disabled={limit === setting.limit} onClick={save}>
                        应用
                    </Button>
                </div>
            )}
        </div>
    );
}
