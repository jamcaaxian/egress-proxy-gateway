import { useCallback, useEffect, useState } from "react";
import { Plus, Wrench, Trash2, Play, Pause, Zap, Loader2 } from "lucide-react";
import { api, errMsg, type NodeAdmin } from "@/api/client";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Badge } from "@/components/ui/badge";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle
} from "@/components/ui/alert-dialog";
import { useToast } from "@/components/ui/use-toast";

const statusBadge: Record<string, { label: string; variant: "success" | "warning" | "destructive" | "secondary" }> = {
    online: { label: "在线 🟢", variant: "success" },
    probing: { label: "测试中 🟡", variant: "warning" },
    down: { label: "失效 🔴", variant: "destructive" }
};

export default function NodesPage() {
    const [nodes, setNodes] = useState<NodeAdmin[]>([]);
    const [filter, setFilter] = useState("");
    const [testing, setTesting] = useState(false);
    const [dialog, setDialog] = useState(false);
    const [delId, setDelId] = useState<number | null>(null);
    const [form, setForm] = useState({
        name: "",
        server: "",
        port: 443,
        protocol: "vless",
        uuid: "",
        password: "",
        cipher: "auto",
        network: "tcp",
        path: "",
        host: "",
        sni: "",
        flow: "",
        remark: "",
        weight: 1
    });
    const { toast } = useToast();

    const load = useCallback(async () => {
        try {
            setNodes((await api.get("/api/admin/nodes")).data);
        } catch (e) {
            toast({ variant: "destructive", title: "加载失败", description: errMsg(e) });
        }
    }, [toast]);

    useEffect(() => {
        void load();
        const t = setInterval(load, 5000);
        return () => clearInterval(t);
    }, [load]);

    const shown = filter ? nodes.filter(n => n.name.includes(filter) || n.server.includes(filter)) : nodes;

    const create = async () => {
        const params: Record<string, unknown> = {};
        if (form.protocol === "vless" || form.protocol === "vmess") params.uuid = form.uuid;
        if (form.protocol === "ss" || form.protocol === "trojan") params.password = form.password;
        if (form.protocol === "ss") params.cipher = form.cipher;
        if (form.network !== "tcp") params.network = form.network;
        if (form.network === "ws")
            params["ws-opts"] = { path: form.path, headers: form.host ? { Host: form.host } : undefined };
        if (form.sni) params.servername = form.sni;
        if (form.flow) params.flow = form.flow;
        if (form.protocol === "vless" || form.protocol === "trojan") params.tls = true;
        try {
            await api.post("/api/admin/nodes", {
                name: form.name,
                server: form.server,
                port: Number(form.port),
                protocol: form.protocol,
                params,
                weight: Number(form.weight),
                remark: form.remark
            });
            toast({ title: "节点已添加" });
            setDialog(false);
            void load();
        } catch (e) {
            toast({ variant: "destructive", title: "添加失败", description: errMsg(e) });
        }
    };

    const toggleEnabled = async (n: NodeAdmin) => {
        try {
            await api.put(`/api/admin/nodes/${n.id}`, { enabled: !n.enabled });
            void load();
        } catch (e) {
            toast({ variant: "destructive", title: "操作失败", description: errMsg(e) });
        }
    };

    const toggleMaintain = async (n: NodeAdmin) => {
        try {
            await api.put(`/api/admin/nodes/${n.id}`, { maintain: !n.maintain });
            void load();
        } catch (e) {
            toast({ variant: "destructive", title: "操作失败", description: errMsg(e) });
        }
    };

    const remove = async () => {
        if (delId == null) return;
        try {
            await api.delete(`/api/admin/nodes/${delId}`);
            toast({ title: "已删除" });
            setDelId(null);
            void load();
        } catch (e) {
            toast({ variant: "destructive", title: "删除失败", description: errMsg(e) });
        }
    };

    const speedTest = async () => {
        setTesting(true);
        try {
            await api.post("/api/admin/nodes/speedtest");
            toast({ title: "测速完成", description: "已刷新全部节点延迟、状态与出口 IP" });
            void load();
        } catch (e) {
            toast({ variant: "destructive", title: "测速失败", description: errMsg(e) });
        } finally {
            setTesting(false);
        }
    };

    return (
        <div className="space-y-4">
            <div className="flex items-center justify-between">
                <h2 className="text-xl font-semibold tracking-tight">节点管理</h2>
                <div className="flex items-center gap-2">
                    <Input
                        className="w-56"
                        placeholder="搜索名称/地址"
                        value={filter}
                        onChange={e => setFilter(e.target.value)}
                    />
                    <Button variant="outline" onClick={speedTest} disabled={testing}>
                        {testing ?
                            <Loader2 className="h-4 w-4 animate-spin" />
                        :   <Zap className="h-4 w-4" />}
                        {testing ? "测速中…" : "一键测速"}
                    </Button>
                    <Button onClick={() => setDialog(true)}>
                        <Plus className="h-4 w-4" /> 手动添加
                    </Button>
                </div>
            </div>

            <Card>
                <CardHeader>
                    <CardTitle className="text-base">节点列表</CardTitle>
                </CardHeader>
                <CardContent>
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>名称</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead>地址</TableHead>
                                <TableHead>延迟</TableHead>
                                <TableHead>出口 IP</TableHead>
                                <TableHead>连接</TableHead>
                                <TableHead>权重</TableHead>
                                <TableHead>来源</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {shown.map(n => {
                                const sb = statusBadge[n.status] ?? statusBadge.probing;
                                return (
                                    <TableRow key={n.id} className={n.maintain ? "opacity-60" : undefined}>
                                        <TableCell className="max-w-[220px]">
                                            <div className="truncate font-medium">{n.name}</div>
                                            {n.maintain && <div className="text-xs text-amber-600">维护模式</div>}
                                        </TableCell>
                                        <TableCell>
                                            <Badge variant={sb.variant}>{sb.label}</Badge>
                                        </TableCell>
                                        <TableCell className="text-xs text-muted-foreground">
                                            {n.server}:{n.port} ({n.protocol})
                                        </TableCell>
                                        <TableCell>{n.status === "online" ? `${n.latencyMs} ms` : "-"}</TableCell>
                                        <TableCell className="text-xs">{n.exitIp || "-"}</TableCell>
                                        <TableCell>{n.connectionCount}</TableCell>
                                        <TableCell>{n.weight}</TableCell>
                                        <TableCell>{n.source === "subscription" ? "订阅" : "手动"}</TableCell>
                                        <TableCell className="text-right">
                                            <div className="flex justify-end gap-1">
                                                <Button
                                                    size="sm"
                                                    variant="ghost"
                                                    title={n.enabled ? "禁用" : "启用"}
                                                    onClick={() => void toggleEnabled(n)}
                                                >
                                                    {n.enabled ?
                                                        <Pause className="h-3.5 w-3.5" />
                                                    :   <Play className="h-3.5 w-3.5" />}
                                                </Button>
                                                <Button
                                                    size="sm"
                                                    variant="ghost"
                                                    title="维护模式"
                                                    onClick={() => void toggleMaintain(n)}
                                                >
                                                    <Wrench
                                                        className={`h-3.5 w-3.5 ${n.maintain ? "text-amber-500" : ""}`}
                                                    />
                                                </Button>
                                                <Button
                                                    size="sm"
                                                    variant="ghost"
                                                    className="text-red-500"
                                                    onClick={() => setDelId(n.id)}
                                                >
                                                    <Trash2 className="h-3.5 w-3.5" />
                                                </Button>
                                            </div>
                                        </TableCell>
                                    </TableRow>
                                );
                            })}
                        </TableBody>
                    </Table>
                </CardContent>
            </Card>

            {/* 手动添加 */}
            <Dialog open={dialog} onOpenChange={setDialog}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>手动添加节点</DialogTitle>
                    </DialogHeader>
                    <div className="grid grid-cols-2 gap-3">
                        <div className="col-span-2 space-y-1">
                            <Label>名称</Label>
                            <Input value={form.name} onChange={e => setForm({ ...form, name: e.target.value })} />
                        </div>
                        <div className="space-y-1">
                            <Label>服务器</Label>
                            <Input value={form.server} onChange={e => setForm({ ...form, server: e.target.value })} />
                        </div>
                        <div className="space-y-1">
                            <Label>端口</Label>
                            <Input
                                type="number"
                                value={form.port}
                                onChange={e => setForm({ ...form, port: Number(e.target.value) })}
                            />
                        </div>
                        <div className="space-y-1">
                            <Label>协议</Label>
                            <Select value={form.protocol} onValueChange={v => setForm({ ...form, protocol: v })}>
                                <SelectTrigger>
                                    <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                    <SelectItem value="ss">SS</SelectItem>
                                    <SelectItem value="vmess">VMess</SelectItem>
                                    <SelectItem value="vless">VLESS</SelectItem>
                                    <SelectItem value="trojan">Trojan</SelectItem>
                                </SelectContent>
                            </Select>
                        </div>
                        <div className="space-y-1">
                            <Label>传输</Label>
                            <Select value={form.network} onValueChange={v => setForm({ ...form, network: v })}>
                                <SelectTrigger>
                                    <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                    <SelectItem value="tcp">TCP</SelectItem>
                                    <SelectItem value="ws">WebSocket</SelectItem>
                                    <SelectItem value="grpc">gRPC</SelectItem>
                                </SelectContent>
                            </Select>
                        </div>
                        {(form.protocol === "vless" || form.protocol === "vmess") && (
                            <div className="col-span-2 space-y-1">
                                <Label>UUID</Label>
                                <Input value={form.uuid} onChange={e => setForm({ ...form, uuid: e.target.value })} />
                            </div>
                        )}
                        {(form.protocol === "ss" || form.protocol === "trojan") && (
                            <div className="col-span-2 space-y-1">
                                <Label>密码</Label>
                                <Input
                                    type="password"
                                    value={form.password}
                                    onChange={e => setForm({ ...form, password: e.target.value })}
                                />
                            </div>
                        )}
                        {form.protocol === "ss" && (
                            <div className="col-span-2 space-y-1">
                                <Label>加密方式</Label>
                                <Input
                                    value={form.cipher}
                                    onChange={e => setForm({ ...form, cipher: e.target.value })}
                                    placeholder="aes-256-gcm"
                                />
                            </div>
                        )}
                        {form.network === "ws" && (
                            <>
                                <div className="space-y-1">
                                    <Label>WS 路径</Label>
                                    <Input
                                        value={form.path}
                                        onChange={e => setForm({ ...form, path: e.target.value })}
                                    />
                                </div>
                                <div className="space-y-1">
                                    <Label>WS Host</Label>
                                    <Input
                                        value={form.host}
                                        onChange={e => setForm({ ...form, host: e.target.value })}
                                    />
                                </div>
                            </>
                        )}
                        <div className="space-y-1">
                            <Label>SNI（可选）</Label>
                            <Input value={form.sni} onChange={e => setForm({ ...form, sni: e.target.value })} />
                        </div>
                        <div className="space-y-1">
                            <Label>Flow（可选）</Label>
                            <Input
                                value={form.flow}
                                onChange={e => setForm({ ...form, flow: e.target.value })}
                                placeholder="xtls-rprx-vision"
                            />
                        </div>
                        <div className="space-y-1">
                            <Label>权重</Label>
                            <Input
                                type="number"
                                step="0.1"
                                value={form.weight}
                                onChange={e => setForm({ ...form, weight: Number(e.target.value) })}
                            />
                        </div>
                        <div className="col-span-2 space-y-1">
                            <Label>备注</Label>
                            <Input value={form.remark} onChange={e => setForm({ ...form, remark: e.target.value })} />
                        </div>
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setDialog(false)}>
                            取消
                        </Button>
                        <Button onClick={create}>添加</Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            <AlertDialog open={delId !== null} onOpenChange={o => !o && setDelId(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>删除节点</AlertDialogTitle>
                        <AlertDialogDescription>删除后其上员工会自动迁移，不可恢复。</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>取消</AlertDialogCancel>
                        <AlertDialogAction onClick={remove}>删除</AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}
