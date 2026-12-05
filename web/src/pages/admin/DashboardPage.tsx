import { useCallback } from "react";
import { Server, Users, Plug, ArrowDownUp } from "lucide-react";
import { api, type Stats } from "@/api/client";
import { useQuery } from "@/api/use-query";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { formatBytes, formatRate } from "@/lib/utils";

export default function DashboardPage() {
    const load = useCallback(async (signal: AbortSignal) => (await api.get<Stats>("/api/admin/stats", { signal })).data, []);
    const { data: stats, error } = useQuery(load, 5000);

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
            {error && <p role="alert" className="text-red-700">{error}</p>}
            {stats && !stats.ready && <p role="alert" className="text-red-700">代理未就绪，请检查监听与规则配置。</p>}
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

            {stats && Object.keys(stats.connectionCounts).length > 0 && (
                <Card>
                    <CardHeader><CardTitle className="text-sm">实际连接分布</CardTitle></CardHeader>
                    <CardContent className="grid gap-2 text-sm">
                        {Object.entries(stats.connectionCounts).map(([name, count]) => (
                            <div key={name} className="flex justify-between gap-4"><span>{name}</span><span>{count}</span></div>
                        ))}
                    </CardContent>
                </Card>
            )}

            {stats && (stats.maintainNodes > 0 || stats.downNodes > 0) && (
                <Card>
                    <CardHeader>
                        <CardTitle className="text-sm">告警</CardTitle>
                    </CardHeader>
                    <CardContent className="space-y-2">
                        {stats.downNodes > 0 && (
                            <div className="flex items-center gap-2 text-sm">
                                <Badge variant="destructive">失效</Badge>
                                <span>{stats.downNodes} 个节点失效</span>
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
