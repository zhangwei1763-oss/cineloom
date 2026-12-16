import { useState } from "react";
import { createPortal } from "react-dom";
import { ChevronLeft, ChevronRight, FolderTree, X } from "lucide-react";

type Group = {id: string; title: string; items: {id: string; title: string}[]};

export function ProjectNavigator({groups, current, select, background, color, border}: {
    groups: Group[]; current?: string; select?: (id: string) => void;
    background: string; color: string; border: string;
}) {
    const [open, setOpen] = useState(false);
    const [query, setQuery] = useState("");
    const [collapsed, setCollapsed] = useState<Record<string,boolean>>({});
    const group = groups.find(g => g.items.some(item => item.id === current));
    const idx = group?.items.findIndex(item => item.id === current) ?? -1;
    const term = query.trim().toLowerCase();
    if (!groups.length || !select) return null;
    return <>
        <button type="button" aria-expanded={open} title="项目树" aria-label="项目树" className="p-1" onClick={() => setOpen(!open)}><FolderTree size={16}/></button>
        {group && group.items.length > 1 && <>
            <button type="button" aria-label="上一集" title="上一集" className="disabled:opacity-30" disabled={idx <= 0} onClick={() => select(group.items[idx-1].id)}><ChevronLeft size={16}/></button>
            <span className="text-xs tabular-nums">{idx+1}/{group.items.length}</span>
            <button type="button" aria-label="下一集" title="下一集" className="disabled:opacity-30" disabled={idx >= group.items.length-1} onClick={() => select(group.items[idx+1].id)}><ChevronRight size={16}/></button>
        </>}
        {open && createPortal(<aside aria-label="项目画布树" data-canvas-keyboard-scope data-canvas-no-zoom
            className="fixed left-16 top-20 z-40 flex max-h-[70vh] w-64 flex-col gap-2 rounded-xl border p-3 text-sm shadow-xl"
            style={{background, color, borderColor:border}}
            onPointerDown={e=>e.stopPropagation()} onWheel={e=>e.stopPropagation()} onKeyDown={e=>{e.stopPropagation();if(e.key==="Escape")setOpen(false);}}>
            <div className="flex justify-between"><strong>项目与画布</strong><button type="button" aria-label="收起项目树" onClick={()=>setOpen(false)}><X size={16}/></button></div>
            <input placeholder="搜索项目或画布" aria-label="搜索项目或画布" value={query} onChange={e=>setQuery(e.target.value)} className="rounded-md border bg-transparent p-2" style={{borderColor:border}}/>
            <div className="overflow-auto">
                {groups.map(g=>{
                    const hits=g.items.filter(item=>(g.title+" "+item.title).toLowerCase().includes(term));
                    if (!hits.length) return null;
                    const expanded=!!term || !(collapsed[g.id] ?? (g!==group));
                    return <div key={g.id}>
                        <button type="button" aria-expanded={expanded} className="w-full truncate py-2 text-left" onClick={()=>setCollapsed(prev=>({...prev,[g.id]:expanded}))}>{expanded?"▾":"▸"} {g.title} · {hits.length}</button>
                        {expanded && hits.map(item=><button type="button" key={item.id} title={item.title} aria-current={item.id===current?"page":undefined} disabled={item.id===current}
                            className="block w-full truncate rounded-md px-4 py-1.5 text-left hover:bg-gray-400/15 disabled:bg-gray-400/20"
                            onClick={()=>select(item.id)}>{item.id===current?"✓ ":""}{item.title}</button>)}
                    </div>;
                })}
            </div>
        </aside>,document.body)}
    </>;
}
