import { useCallback, useState } from "react";
import { Plus, Wrench, Trash2, Play, Pause, Zap, Loader2, Pencil } from "lucide-react";
import { api, errMsg, type NodeAdmin } from "@/api/client";
import { useQuery } from "@/api/use-query";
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
    const [filter, setFilter] = useState("");
    const [testing, setTesting] = useState(false);
    const [dialog, setDialog] = useState(false);
    const [saving, setSaving] = useState(false);
    const [edit, setEdit] = useState<NodeAdmin | null>(null);
    const [advanced, setAdvanced] = useState("");
    const [delId, setDelId] = useState<number | null>(null);
    const [form, setForm] = useState({
        name: "",
        server: "",
        port: 443,
        protocol: "vless",
        uuid: "",
        password: "",
        cipher: "aes-256-gcm",
        username: "",
        tls: true,
        grpcService: "",
        publicKey: "",
        shortId: "",
        network: "tcp",
        path: "",
        host: "",
        sni: "",
        flow: "",
        remark: "",
        weight: 1
    });
    const { toast } = useToast();

    const load = useCallback(async (signal: AbortSignal) =>
        (await api.get<NodeAdmin[]>("/api/admin/nodes", { signal })).data, []);
    const { data: nodes = [], error, refresh } = useQuery(load, 5000);
    const shown = filter ? nodes.filter(n => n.name.includes(filter) || n.server.includes(filter)) : nodes;

    const create = async () => {
        if (saving) return;
        if (!form.server.trim() || !Number.isInteger(form.port) || form.port < 1 || form.port > 65535 || form.weight <= 0) {
            toast({ variant: "destructive", title: "请检查服务器、端口和权重" });
            return;
        }
        const params: Record<string, unknown> = {};
        if (form.protocol === "vless" || form.protocol === "vmess") params.uuid = form.uuid;
        if (["ss", "trojan", "hysteria2", "socks5", "http"].includes(form.protocol) && form.password) {
            params.password = form.password;
        }
        if ((form.protocol === "socks5" || form.protocol === "http") && form.username) params.username = form.username;
        if (form.protocol === "vmess") params.cipher = "auto";
        if (form.protocol === "ss") params.cipher = form.cipher;
        if (["vless", "vmess", "trojan"].includes(form.protocol) && form.network !== "tcp") params.network = form.network;
        if (params.network === "ws")
            params["ws-opts"] = { path: form.path, headers: form.host ? { Host: form.host } : undefined };
        if (params.network === "grpc" && form.grpcService) params["grpc-opts"] = { "grpc-service-name": form.grpcService };
        if (form.sni) params[form.protocol === "hysteria2" ? "sni" : "servername"] = form.sni;
        if (form.protocol === "vless" && form.publicKey) {
            params["reality-opts"] = { "public-key": form.publicKey, "short-id": form.shortId };
            params["client-fingerprint"] = "chrome";
        }
        if (form.flow) params.flow = form.flow;
        if (["vless", "vmess", "http", "socks5"].includes(form.protocol)) params.tls = form.tls;
        if (form.protocol === "vless" && form.publicKey) params.tls = true;
        setSaving(true);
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
            setForm(current => ({ ...current, password: "", uuid: "", publicKey: "", shortId: "" }));
            refresh();
        } catch (e) {
            toast({ variant: "destructive", title: "添加失败", description: errMsg(e) });
        } finally {
            setSaving(false);
        }
    };

    const saveEdit = async () => {
        if (!edit || saving) return;
        setSaving(true);
        try {
            const body: Record<string, unknown> = { name: edit.name, weight: edit.weight, remark: edit.remark };
            if (edit.source === "manual") {
                body.server = edit.server;
                body.port = edit.port;
                if (advanced.trim()) {
                    const params: unknown = JSON.parse(advanced);
                    if (!params || typeof params !== "object" || Array.isArray(params)) {
                        throw new Error("连接参数须为 JSON 对象");
                    }
                    body.params = params;
                }
            }
            await api.put(`/api/admin/nodes/${edit.id}`, body);
            setEdit(null);
            setAdvanced("");
            refresh();
            toast({ title: "节点设置已生效" });
        } catch (reason) {
            toast({ variant: "destructive", title: "保存失败", description: errMsg(reason) });
        } finally {
            setSaving(false);
        }
    };

    const toggleEnabled = async (n: NodeAdmin) => {
        try {
            await api.put(`/api/admin/nodes/${n.id}`, { enabled: !n.enabled });
            refresh();
        } catch (e) {
            toast({ variant: "destructive", title: "操作失败", description: errMsg(e) });
        }
    };

    const toggleMaintain = async (n: NodeAdmin) => {
        try {
            await api.put(`/api/admin/nodes/${n.id}`, { maintain: !n.maintain });
            refresh();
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
            refresh();
        } catch (e) {
            toast({ variant: "destructive", title: "删除失败", description: errMsg(e) });
        }
    };

    const speedTest = async () => {
        setTesting(true);
        try {
            await api.post("/api/admin/nodes/speedtest");
            toast({ title: "已请求测速", description: "结果将在节点列表中更新" });
            refresh();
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

            {error && <p role="alert" className="text-red-700">{error}</p>}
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
                                            <Badge title={n.configError || undefined} variant={n.configError ? "destructive" : n.enabled ? sb.variant : "secondary"}>{n.configError ? "配置错误" : n.enabled ? sb.label : "停用"}</Badge>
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
                                                <Button size="sm" variant="ghost" aria-label="编辑节点" onClick={() => { setEdit(n); setAdvanced(""); }}>
                                                    <Pencil className="h-3.5 w-3.5" />
                                                </Button>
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
                <DialogContent className="max-h-[90vh] overflow-auto">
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
                            <Select value={form.protocol} onValueChange={v => setForm({ ...form, protocol: v, tls: v === "vless", network: "tcp" })}>
                                <SelectTrigger>
                                    <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                    <SelectItem value="ss">SS</SelectItem>
                                    <SelectItem value="vmess">VMess</SelectItem>
                                    <SelectItem value="vless">VLESS</SelectItem>
                                    <SelectItem value="trojan">Trojan</SelectItem>
                                    <SelectItem value="hysteria2">Hysteria2</SelectItem>
                                    <SelectItem value="socks5">SOCKS5</SelectItem>
                                    <SelectItem value="http">HTTP / HTTPS</SelectItem>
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
                        {["ss", "trojan", "hysteria2", "http", "socks5"].includes(form.protocol) && (
                            <div className="col-span-2 space-y-1">
                                <Label>密码</Label>
                                <Input
                                    type="password"
                                    value={form.password}
                                    onChange={e => setForm({ ...form, password: e.target.value })}
                                />
                            </div>
                        )}
                        {["http", "socks5"].includes(form.protocol) && (
                            <label className="space-y-1 text-sm">用户名
                                <Input value={form.username} onChange={e => setForm({ ...form, username: e.target.value })} />
                            </label>
                        )}
                        {["vless", "vmess", "http", "socks5"].includes(form.protocol) && (
                            <label className="flex items-center gap-2 text-sm">
                                <input type="checkbox" checked={form.tls} onChange={e => setForm({ ...form, tls: e.target.checked })} /> 启用 TLS
                            </label>
                        )}
                        {form.network === "grpc" && (
                            <label className="col-span-2 space-y-1 text-sm">gRPC 服务名
                                <Input value={form.grpcService} onChange={e => setForm({ ...form, grpcService: e.target.value })} />
                            </label>
                        )}
                        {form.protocol === "vless" && (
                            <>
                                <label className="space-y-1 text-sm">REALITY 公钥
                                    <Input value={form.publicKey} onChange={e => setForm({ ...form, publicKey: e.target.value })} />
                                </label>
                                <label className="space-y-1 text-sm">REALITY Short ID
                                    <Input value={form.shortId} onChange={e => setForm({ ...form, shortId: e.target.value })} />
                                </label>
                            </>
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
                        <Button onClick={create} disabled={saving}>{saving ? "正在校验…" : "添加"}</Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            <Dialog open={edit !== null} onOpenChange={open => { if (!open && !saving) setEdit(null); }}>
                {edit && (
                    <DialogContent className="max-h-[90vh] overflow-auto">
                        <DialogHeader><DialogTitle>编辑节点</DialogTitle></DialogHeader>
                        <div className="space-y-3">
                            <label className="block text-sm">名称
                                <Input value={edit.name} onChange={e => setEdit({ ...edit, name: e.target.value })} />
                            </label>
                            <label className="block text-sm">权重
                                <Input type="number" min="0.1" max="100" step="0.1" value={edit.weight}
                                    onChange={e => setEdit({ ...edit, weight: Number(e.target.value) })} />
                            </label>
                            <label className="block text-sm">备注
                                <Input value={edit.remark} onChange={e => setEdit({ ...edit, remark: e.target.value })} />
                            </label>
                            {edit.source === "manual" && (
                                <>
                                    <label className="block text-sm">服务器
                                        <Input value={edit.server} onChange={e => setEdit({ ...edit, server: e.target.value })} />
                                    </label>
                                    <label className="block text-sm">端口
                                        <Input type="number" min="1" max="65535" value={edit.port}
                                            onChange={e => setEdit({ ...edit, port: Number(e.target.value) })} />
                                    </label>
                                    <label className="block text-sm">要更新的协议参数（JSON，留空保留）
                                        <textarea className="mt-1 min-h-20 w-full rounded-md border p-2 font-mono"
                                            value={advanced} onChange={e => setAdvanced(e.target.value)} spellCheck={false} />
                                    </label>
                                </>
                            )}
                        </div>
                        <DialogFooter>
                            <Button variant="outline" disabled={saving} onClick={() => setEdit(null)}>取消</Button>
                            <Button disabled={saving} onClick={saveEdit}>保存</Button>
                        </DialogFooter>
                    </DialogContent>
                )}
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
