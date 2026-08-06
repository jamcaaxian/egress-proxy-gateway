import { useEffect, useState } from "react";
import { Server, Users, Plug, ArrowDownUp } from "lucide-react";
import { api, type Stats } from "@/api/client";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { formatBytes, formatRate } from "@/lib/utils";

export default function DashboardPage() {
    const [stats, setStats] = useState<Stats | null>(null);

    useEffect(() => {
        const load = () => api.get("/api/admin/stats").then(r => setStats(r.data));
        void load();
        const t = setInterval(load, 5000);
        return () => clearInterval(t);
    }, []);

    const items = [
        { label: "节点总数", value: stats?.nodeCount ?? "-", icon: Server },
        { label: "在线节点", value: stats?.onlineNodes ?? "-", icon: Server, cls: "text-emerald-600" },
        { label: "失效节点", value: stats?.downNodes ?? "-", icon: Server, cls: "text-red-500" },
        { label: "活跃会话", value: stats?.activeSessions ?? "-", icon: Users },
        { label: "当前连接", value: stats?.connections ?? "-", icon: Plug },
        { label: "累计下行", value: stats ? formatBytes(stats.traffic.downloadTotal) : "-", icon: ArrowDownUp }
    ];

    return (
        <div className="space-y-6">
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
                {items.map(it => (
                    <Card key={it.label}>
                        <CardHeader className="flex-row items-center justify-between space-y-0 pb-2">
                            <CardTitle className="text-sm text-muted-foreground">{it.label}</CardTitle>
                            <it.icon className="h-4 w-4 text-muted-foreground" />
                        </CardHeader>
                        <CardContent>
                            <div className={`text-2xl font-semibold ${it.cls ?? ""}`}>{it.value}</div>
                        </CardContent>
                    </Card>
                ))}
                <Card>
                    <CardHeader className="flex-row items-center justify-between space-y-0 pb-2">
                        <CardTitle className="text-sm text-muted-foreground">实时速率</CardTitle>
                        <ArrowDownUp className="h-4 w-4 text-muted-foreground" />
                    </CardHeader>
                    <CardContent>
                        <div className="space-y-1 text-sm">
                            <div className="flex justify-between">
                                <span className="text-muted-foreground">上行</span>
                                <span>{stats ? formatRate(stats.traffic.upRate) : "-"}</span>
                            </div>
                            <div className="flex justify-between">
                                <span className="text-muted-foreground">下行</span>
                                <span>{stats ? formatRate(stats.traffic.downRate) : "-"}</span>
                            </div>
                        </div>
                    </CardContent>
                </Card>
            </div>

            {stats && (stats.maintainNodes > 0 || stats.downNodes > 0) && (
                <Card>
                    <CardHeader>
                        <CardTitle className="text-sm">告警</CardTitle>
                    </CardHeader>
                    <CardContent className="space-y-2">
                        {stats.downNodes > 0 && (
                            <div className="flex items-center gap-2 text-sm">
                                <Badge variant="destructive">失效</Badge>
                                <span>{stats.downNodes} 个节点失效，其员工已自动迁移</span>
                            </div>
                        )}
                        {stats.maintainNodes > 0 && (
                            <div className="flex items-center gap-2 text-sm">
                                <Badge variant="warning">维护中</Badge>
                                <span>{stats.maintainNodes} 个节点处于维护模式</span>
                            </div>
                        )}
                    </CardContent>
                </Card>
            )}
        </div>
    );
}
