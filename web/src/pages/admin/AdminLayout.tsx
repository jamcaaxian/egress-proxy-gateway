import { useEffect, useState } from "react"
import { NavLink, Outlet, useNavigate } from "react-router-dom"
import {
  LayoutDashboard, ListOrdered, Server, Plug, ScrollText, Settings2, LogIn, Users, LogOut, ShieldCheck,
} from "lucide-react"
import { api } from "@/api/client"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

const navs = [
  { to: "/admin/dashboard", label: "概览", icon: LayoutDashboard },
  { to: "/admin/subscriptions", label: "订阅管理", icon: ListOrdered },
  { to: "/admin/nodes", label: "节点管理", icon: Server },
  { to: "/admin/connections", label: "连接监控", icon: Plug },
  { to: "/admin/rules", label: "规则配置", icon: ScrollText },
  { to: "/admin/settings", label: "系统设置", icon: Settings2 },
  { to: "/admin/logs", label: "日志", icon: LogIn },
  { to: "/admin/admins", label: "账号管理", icon: Users },
]

export default function AdminLayout() {
  const nav = useNavigate()
  const [me, setMe] = useState<{ username: string } | null>(null)

  useEffect(() => {
    api
      .get("/api/admin/me")
      .then((r) => setMe(r.data.admin))
      .catch(() => nav("/admin/login"))
  }, [nav])

  const logout = async () => {
    await api.post("/api/admin/logout")
    nav("/admin/login")
  }

  return (
    <div className="flex min-h-screen bg-slate-100">
      <aside className="flex w-56 flex-col border-r bg-white">
        <div className="flex items-center gap-2 border-b px-4 py-4">
          <ShieldCheck className="h-5 w-5 text-primary" />
          <span className="font-semibold">网关管理后台</span>
        </div>
        <nav className="flex-1 space-y-1 p-3">
          {navs.map((n) => (
            <NavLink
              key={n.to}
              to={n.to}
              className={({ isActive }) =>
                cn(
                  "flex items-center gap-3 rounded-md px-3 py-2 text-sm transition-colors",
                  isActive ? "bg-primary/10 text-primary font-medium" : "text-slate-600 hover:bg-slate-100",
                )
              }
            >
              <n.icon className="h-4 w-4" />
              {n.label}
            </NavLink>
          ))}
        </nav>
        <div className="border-t p-3">
          {me && (
            <div className="flex items-center justify-between">
              <span className="text-sm text-muted-foreground">{me.username}</span>
              <Button variant="ghost" size="sm" onClick={logout}>
                <LogOut className="h-4 w-4" />
              </Button>
            </div>
          )}
        </div>
      </aside>
      <main className="flex-1 overflow-auto p-6">
        <Outlet />
      </main>
    </div>
  )
}
