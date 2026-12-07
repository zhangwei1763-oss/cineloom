import { Bug } from "lucide-react";
import { useNavigate } from "react-router";
import { WorkspaceSidebarTooltip } from "./workspace-sidebar-tooltip";
import { cn } from "@/lib/utils";

export function WorkspaceSidebarSocialLinks({ collapsed }: { collapsed: boolean; onExpand?: () => void }) {
    const navigate = useNavigate();

    const diagnosticsButton = (
        <button
            type="button"
            className={cn("app-workspace-nav-link group relative flex w-full items-center gap-2 rounded-[var(--r-md)] text-left", collapsed && "is-collapsed")}
            aria-label="问题诊断"
            title={collapsed ? undefined : "问题诊断"}
            onClick={() => navigate("/settings?section=diagnostics")}
        >
            <span className="app-workspace-nav-main flex min-w-0 items-center gap-2.5">
                <span className="app-workspace-nav-icon" aria-hidden="true"><Bug className="size-4" strokeWidth={1.8} /></span>
                {!collapsed ? <span className="app-workspace-nav-title truncate">问题诊断</span> : null}
            </span>
        </button>
    );

    return (
        <div className={cn("mb-0.5 grid min-w-0 items-center", collapsed && "justify-items-center")}>
            {collapsed ? <WorkspaceSidebarTooltip title="问题诊断">{diagnosticsButton}</WorkspaceSidebarTooltip> : diagnosticsButton}
        </div>
    );
}
