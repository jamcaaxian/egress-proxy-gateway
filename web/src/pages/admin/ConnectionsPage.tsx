import { useCallback, useEffect, useRef, useState } from "react";
import { RefreshCw, ArrowRightLeft } from "lucide-react";
import { api, errMsg, type ConnInfo } from "@/api/client";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { formatBytes, formatRate } from "@/lib/utils";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useToast } from "@/components/ui/use-toast";

export default function ConnectionsPage() {
    const [conns, setConns] = useState<ConnInfo[]>([]);
    const [filterIP, setFilterIP] = useState("");
    const [filterNode, setFilterNode] = useState("");
    const [switchIP, setSwitchIP] = useState<string | null>(null);
    const { toast } = useToast();
    const timer = useRef<ReturnType<typeof setInterval> | null>(null);

    const load = useCallback(async () => {
        try {
            const params: Record<string, string> = {};
            if (filterIP) params.ip = filterIP;
            if (filterNode) params.node_id = filterNode;
            setConns((await api.get("/api/admin/connections", { params })).data);
        } catch (e) {
            toast({ variant: "destructive", title: "加载失败", description: errMsg(e) });
        }
    }, [filterIP, filterNode, toast]);

    useEffect(() => {
        void load();
        timer.current = setInterval(load, 3000);
        return () => {
            if (timer.current) clearInterval(timer.current);
        };
    }, [load]);

    const doSwitch = async () => {
        if (!switchIP) return;
        try {
            await api.post(`/api/admin/connections/${encodeURIComponent(switchIP)}/switch`, { nodeId: 0 });
            toast({ title: "已切换", description: `${switchIP} 已重新分配节点` });
            setSwitchIP(null);
            void load();
        } catch (e) {
            toast({ variant: "destructive", title: "切换失败", description: errMsg(e) });
        }
    };

    return (
        <div className="space-y-4">
            <div className="flex items-center justify-between">
                <h2 className="text-xl font-semibold tracking-tight">连接监控</h2>
                <Button variant="outline" size="sm" onClick={() => void load()}>
                    <RefreshCw className="h-4 w-4" /> 刷新
                </Button>
            </div>
            <div className="flex gap-2">
                <Input
                    className="w-48"
                    placeholder="按源 IP 筛选"
                    value={filterIP}
                    onChange={e => setFilterIP(e.target.value)}
                />
                <Input
                    className="w-48"
                    placeholder="按节点筛选"
                    value={filterNode}
                    onChange={e => setFilterNode(e.target.value)}
                />
            </div>

            <Card>
                <CardHeader>
                    <CardTitle className="text-base">实时连接（每 3 秒刷新）</CardTitle>
                </CardHeader>
                <CardContent>
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>源 IP</TableHead>
                                <TableHead>节点</TableHead>
                                <TableHead>目标</TableHead>
                                <TableHead>时长</TableHead>
                                <TableHead>上行</TableHead>
                                <TableHead>下行</TableHead>
                                <TableHead>↑速率</TableHead>
                                <TableHead>↓速率</TableHead>
                                <TableHead>规则</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {conns.map(c => (
                                <TableRow key={c.id}>
                                    <TableCell className="font-mono text-xs">{c.sourceIP}</TableCell>
                                    <TableCell className="text-xs">{c.node || "-"}</TableCell>
                                    <TableCell className="max-w-[160px] truncate text-xs">
                                        {c.destHost}:{c.destPort}
                                    </TableCell>
                                    <TableCell className="text-xs">{c.duration}</TableCell>
                                    <TableCell className="text-xs">{formatBytes(c.upload)}</TableCell>
                                    <TableCell className="text-xs">{formatBytes(c.download)}</TableCell>
                                    <TableCell className="text-xs text-emerald-600">{formatRate(c.upRate)}</TableCell>
                                    <TableCell className="text-xs text-blue-600">{formatRate(c.downRate)}</TableCell>
                                    <TableCell className="max-w-[120px] truncate text-xs text-muted-foreground">
                                        {c.rule} {c.rulePayload}
                                    </TableCell>
                                    <TableCell className="text-right">
                                        <Button size="sm" variant="ghost" onClick={() => setSwitchIP(c.sourceIP)}>
                                            <ArrowRightLeft className="h-3.5 w-3.5" />
                                        </Button>
                                    </TableCell>
                                </TableRow>
                            ))}
                            {conns.length === 0 && (
                                <TableRow>
                                    <TableCell colSpan={10} className="py-8 text-center text-muted-foreground">
                                        暂无活动连接
                                    </TableCell>
                                </TableRow>
                            )}
                        </TableBody>
                    </Table>
                </CardContent>
            </Card>

            <Dialog open={switchIP !== null} onOpenChange={o => !o && setSwitchIP(null)}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>切换员工节点</DialogTitle>
                    </DialogHeader>
                    <p className="text-sm text-muted-foreground">
                        将员工 <span className="font-mono">{switchIP}</span>{" "}
                        的节点切换到评分最优的其他节点（避开当前）。
                    </p>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setSwitchIP(null)}>
                            取消
                        </Button>
                        <Button onClick={doSwitch}>确认切换</Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </div>
    );
}
