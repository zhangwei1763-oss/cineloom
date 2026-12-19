import { useRef } from "react";
import { ArrowRight, BookOpen, ExternalLink, Plus, X } from "lucide-react";
import { Link, useNavigate } from "react-router";
import { isEmbeddedRuntime } from "@/lib/embedded-runtime";
import type { CanvasLibrarySummary } from "@/services/api/workspace-data";
import { ProjectPreview } from "@/components/canvas/canvas-project-card";
import { beefTVCapabilityItems } from "./home-data";
function formatDate(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "刚刚更新";
    return new Intl.DateTimeFormat("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit" }).format(date).replaceAll("/", "-");
}

export function HomeDashboard({ projects, loading }: { projects: CanvasLibrarySummary[]; loading: boolean }) {
    const navigate = useNavigate();
    const guide = useRef<HTMLDialogElement>(null);
    const guideUrl = "./使用说明.html";
    const membershipUrl = "https://pawpair.fun/";
    const openExternalUrl = (event: React.MouseEvent<HTMLAnchorElement>, url: string) => {
        if (window.runtime?.BrowserOpenURL) {
            event.preventDefault();
            window.runtime.BrowserOpenURL(url);
        }
    };
    return (
        <main className="beeftv-home" aria-label="CineLoom 首页">
            <section className="beeftv-home-hero" aria-label="新建画布">
                <span className="beeftv-home-dot-base" aria-hidden />
                <span className="beeftv-home-dot-flow" aria-hidden />
                <span className="beeftv-home-dot-flow beeftv-home-dot-flow-delay" aria-hidden />
                <div className="cineloom-hero-links">
                    <a
                        className="cineloom-guide-link cineloom-membership-link"
                        href={membershipUrl}
                        target="_blank"
                        rel="noopener noreferrer"
                        title={membershipUrl}
                        onClick={(event) => openExternalUrl(event, membershipUrl)}
                    >
                        <ExternalLink size={15} /> 订阅会员请点击链接
                    </a>
                    <a className="cineloom-guide-link" href={guideUrl} onClick={(event) => {
                        if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || !guide.current?.showModal) return;
                        event.preventDefault();
                        guide.current.showModal();
                    }}>
                        <BookOpen size={16} /> 使用说明
                    </a>
                </div>
                <button type="button" className="beeftv-home-create" onClick={() => navigate("/canvas?mode=new")}>
                    <span className="beeftv-home-create-icon"><Plus /></span>
                    <span className="beeftv-home-create-title">新建画布创作</span>
                </button>
            </section>

            <dialog ref={guide} className="cineloom-guide" aria-label="CineLoom 使用说明">
                <header>
                    <strong>使用说明</strong>
                    <a href={guideUrl} download="使用说明.html">下载离线版</a>
                    <button type="button" aria-label="关闭使用说明" onClick={() => guide.current?.close()}><X size={18} /></button>
                </header>
                <iframe loading="lazy" title="CineLoom 图文使用说明" src={guideUrl} />
            </dialog>

            <nav className="beeftv-capabilities" aria-label="创作能力">
                {beefTVCapabilityItems.filter((item) => item.id !== "agent" || !isEmbeddedRuntime()).map(({ id, label, detail, to, icon: Icon, disabled }) => (
                    disabled ? (
                        <span key={id} className="beeftv-capability is-disabled" aria-disabled="true" title={`${label}：${detail}`}>
                            <span className="beeftv-capability-icon"><Icon /></span>
                            <strong>{label}</strong>
                        </span>
                    ) : (
                        <Link key={id} to={to} className="beeftv-capability" title={detail}>
                            <span className="beeftv-capability-icon"><Icon /></span>
                            <strong>{label}</strong>
                        </Link>
                    )
                ))}
            </nav>

            <section className="beeftv-home-section beeftv-recents">
                <header className="beeftv-section-heading"><h2>最近项目</h2><Link to="/project">查看全部 <ArrowRight /></Link></header>
                <div className="beeftv-recent-grid">
                    {loading ? Array.from({ length: 4 }, (_, index) => <div className="beeftv-recent-card is-loading" key={index} />) : projects.length ? projects.map((project) => {
                        return <Link to={`/canvas/${project.id}`} className="beeftv-recent-card" key={project.id}>
                            <span className="beeftv-recent-preview"><ProjectPreview project={{ id: project.id, nodes: project.previewNodes }} emptyVariant="libtv" /></span>
                            <span className="beeftv-recent-copy"><strong>{project.title || "未命名"}</strong><small>{formatDate(project.updatedAt)}</small></span>
                            <ArrowRight className="beeftv-recent-arrow" />
                        </Link>;
                    }) : <button type="button" className="beeftv-recent-card is-empty" onClick={() => navigate("/canvas?mode=new")}><span className="beeftv-recent-preview"><Plus /></span><span className="beeftv-recent-copy"><strong>创建第一个画布</strong><small>让灵感有一个开始的地方</small></span></button>}
                </div>
            </section>
        </main>
    );
}
