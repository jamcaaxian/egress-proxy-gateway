import { useEffect, useState } from "react";
import { NavLink, Outlet, useNavigate } from "react-router-dom";
import {
    LayoutDashboard,
    ListOrdered,
    Server,
    Plug,
    ScrollText,
    Settings2,
    LogIn,
    Users,
    LogOut,
    ShieldCheck
} from "lucide-react";
import { api, errMsg, sessionExpiredEvent } from "@/api/client";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

const navs = [
    { to: "/admin/dashboard", label: "概览", icon: LayoutDashboard },
    { to: "/admin/subscriptions", label: "订阅管理", icon: ListOrdered },
    { to: "/admin/nodes", label: "节点管理", icon: Server },
    { to: "/admin/connections", label: "连接监控", icon: Plug },
    { to: "/admin/rules", label: "规则配置", icon: ScrollText },
    { to: "/admin/settings", label: "系统设置", icon: Settings2 },
    { to: "/admin/logs", label: "日志", icon: LogIn },
    { to: "/admin/admins", label: "账号管理", icon: Users }
];

export default function AdminLayout() {
    const nav = useNavigate();
    const [me, setMe] = useState<{ username: string } | null>(null);

    const [error, setError] = useState("");
    useEffect(() => {
        const controller = new AbortController();
        const expired = () => nav("/admin/login", { replace: true });
        window.addEventListener(sessionExpiredEvent, expired);
        api.get("/api/admin/me", { signal: controller.signal })
            .then(r => setMe(r.data.admin))
            .catch(reason => {
                if (controller.signal.aborted) return;
                if (reason.response?.status === 401) expired();
                else setError(errMsg(reason));
            });
        return () => {
            controller.abort();
            window.removeEventListener(sessionExpiredEvent, expired);
        };
    }, [nav]);

    const logout = async () => {
        try {
            await api.post("/api/admin/logout");
            nav("/admin/login", { replace: true });
        } catch (reason) {
            setError(errMsg(reason));
        }
    };

    if (!me) return <p className="p-6" role="status">{error || "正在验证管理员会话…"}</p>;

    return (
        <div className="flex h-screen overflow-hidden bg-slate-50">
            {/* 侧边栏固定窗口高度：半透明材料 + 模糊（apple-design §12），内容区独立滚动 */}
            <aside className="flex w-16 shrink-0 md:w-56 flex-col border-r border-slate-200/70 bg-white/70 backdrop-blur-xl">
                <div className="flex items-center gap-2.5 border-b border-slate-200/60 px-4 py-4">
                    <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-primary/10 text-primary">
                        <ShieldCheck className="h-4 w-4" />
                    </div>
                    <span className="hidden font-semibold tracking-tight md:inline">网关管理后台</span>
                </div>
                <nav className="flex-1 space-y-0.5 overflow-y-auto p-3">
                    {navs.map(n => (
                        <NavLink
                            key={n.to}
                            to={n.to}
                            className={({ isActive }) =>
                                cn(
                                    "group relative flex items-center gap-3 rounded-lg px-3 py-2 text-sm transition-colors duration-150",
                                    isActive ?
                                        "bg-primary/10 font-medium text-primary"
                                    :   "text-slate-600 hover:bg-slate-100/80 hover:text-slate-900"
                                )
                            }
                        >
                            {({ isActive }) => (
                                <>
                                    <span
                                        className={cn(
                                            "absolute left-0 top-1/2 h-4 w-0.5 -translate-y-1/2 rounded-full bg-primary transition-opacity",
                                            isActive ? "opacity-100" : "opacity-0"
                                        )}
                                    />
                                    <n.icon className="h-4 w-4" />
                                    <span className="sr-only md:not-sr-only">{n.label}</span>
                                </>
                            )}
                        </NavLink>
                    ))}
                </nav>
                <div className="border-t border-slate-200/60 p-3">
                    {me && (
                        <div className="flex items-center justify-between rounded-lg bg-slate-100/80 px-3 py-2">
                            <span className="hidden truncate text-sm font-medium md:inline">{me.username}</span>
                            <Button variant="ghost" size="sm" aria-label="退出登录" onClick={logout}>
                                <LogOut className="h-4 w-4" />
                            </Button>
                        </div>
                    )}
                </div>
            </aside>
            {/* 内容区独立滚动，侧边栏不受影响 */}
            <main className="flex-1 overflow-y-auto">
                <div className="p-6">
                    {error && <p role="alert" className="mb-3 text-red-700">{error}</p>}
                    <Outlet />
                </div>
            </main>
        </div>
    );
}
