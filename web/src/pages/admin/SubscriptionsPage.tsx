import { useCallback, useState } from "react";
import { Plus, RefreshCw, Trash2, Pencil, Power } from "lucide-react";
import { api, errMsg, type Subscription } from "@/api/client";
import { useQuery } from "@/api/use-query";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Badge } from "@/components/ui/badge";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useToast } from "@/components/ui/use-toast";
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

export default function SubscriptionsPage() {
    const [dialog, setDialog] = useState(false);
    const [name, setName] = useState("");
    const [url, setUrl] = useState("");
    const [autoUpdate, setAutoUpdate] = useState(0);
    const [format, setFormat] = useState<Subscription["format"]>("auto");
    const [editing, setEditing] = useState<Subscription | null>(null);
    const [saving, setSaving] = useState(false);
    const [updatingId, setUpdatingId] = useState<number | null>(null);
    const [deleteId, setDeleteId] = useState<number | null>(null);
    const { toast } = useToast();

    const load = useCallback(async (signal: AbortSignal) =>
        (await api.get<Subscription[]>("/api/admin/subscriptions", { signal })).data, []);
    const { data: subs = [], error, refresh } = useQuery(load);

    const open = (sub: Subscription | null) => {
        setEditing(sub);
        setName(sub?.name ?? "");
        setUrl("");
        setFormat(sub?.format ?? "auto");
        setAutoUpdate(sub?.autoUpdateMinutes ?? 0);
        setDialog(true);
    };

    const save = async () => {
        if (saving) return;
        if (!editing && !url.trim()) {
            toast({ variant: "destructive", title: "URL 不能为空" });
            return;
        }
        setSaving(true);
        try {
            const body = { name, format, autoUpdateMinutes: autoUpdate };
            if (editing) {
                await api.put(`/api/admin/subscriptions/${editing.id}`, url.trim() ? { ...body, url } : body);
            } else {
                await api.post("/api/admin/subscriptions", { ...body, url, enabled: true });
            }
            toast({ title: editing ? "订阅已更新" : "订阅已添加" });
            setDialog(false);
            setUrl("");
            refresh();
        } catch (reason) {
            toast({ variant: "destructive", title: "保存失败", description: errMsg(reason) });
        } finally {
            setSaving(false);
        }
    };

    const toggle = async (sub: Subscription) => {
        try {
            await api.put(`/api/admin/subscriptions/${sub.id}`, { enabled: !sub.enabled });
            refresh();
        } catch (reason) {
            toast({ variant: "destructive", title: "操作失败", description: errMsg(reason) });
        }
    };

    const update = async (id: number) => {
        setUpdatingId(id);
        try {
            const r = await api.post(`/api/admin/subscriptions/${id}/update`);
            toast({ title: "更新完成", description: [`新增 ${r.data.added} · 更新 ${r.data.updated} · 移除 ${r.data.removed} · 跳过 ${r.data.skipped}`, ...(r.data.warnings?.slice(0,3) ?? [])].join(" · ") });
            refresh();
        } catch (e) {
            toast({ variant: "destructive", title: "更新失败", description: errMsg(e) });
        } finally {
            setUpdatingId(null);
        }
    };

    const remove = async (id: number) => {
        try {
            await api.delete(`/api/admin/subscriptions/${id}`);
            toast({ title: "已删除" });
            setDeleteId(null);
            refresh();
        } catch (e) {
            toast({ variant: "destructive", title: "删除失败", description: errMsg(e) });
        }
    };

    return (
        <div className="space-y-4">
            <div className="flex items-center justify-between">
                <h2 className="text-xl font-semibold tracking-tight">订阅管理</h2>
                <Button onClick={() => open(null)}>
                    <Plus className="h-4 w-4" /> 添加订阅
                </Button>
            </div>

            {error && <p role="alert" className="text-red-700">{error}</p>}
            <Card>
                <CardHeader>
                    <CardTitle className="text-base">订阅列表</CardTitle>
                </CardHeader>
                <CardContent>
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>名称</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead>节点数</TableHead>
                                <TableHead>自动更新</TableHead>
                                <TableHead>最近更新</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {subs.map(s => (
                                <TableRow key={s.id}>
                                    <TableCell className="font-medium">{s.name}<div className="text-xs text-muted-foreground">{s.host}</div></TableCell>
                                    <TableCell>
                                        <Badge variant={s.enabled ? "success" : "secondary"}>
                                            {s.enabled ? "启用" : "停用"}
                                        </Badge>
                                    </TableCell>
                                    <TableCell>{s.nodeCount}</TableCell>
                                    <TableCell>{s.autoUpdateMinutes ? `${s.autoUpdateMinutes} 分钟` : "跟随全局"}</TableCell>
                                    <TableCell className="text-muted-foreground">
                                        {s.lastUpdateAt ? new Date(s.lastUpdateAt).toLocaleString() : "从未"}
                                    </TableCell>
                                    <TableCell className="text-right">
                                        <Button
                                            size="sm"
                                            variant="outline"
                                            onClick={() => void update(s.id)}
                                            disabled={!s.enabled || updatingId !== null}
                                        >
                                            <RefreshCw
                                                className={`h-3.5 w-3.5 ${updatingId === s.id ? "animate-spin" : ""}`}
                                            />{" "}
                                            更新
                                        </Button>
                                        <Button size="sm" variant="ghost" aria-label="编辑订阅" onClick={() => open(s)}>
                                            <Pencil className="h-4 w-4" />
                                        </Button>
                                        <Button size="sm" variant="ghost" aria-label={s.enabled ? "停用订阅" : "启用订阅"} onClick={() => void toggle(s)}>
                                            <Power className="h-4 w-4" />
                                        </Button>
                                        <Button
                                            size="sm"
                                            variant="ghost"
                                            className="text-red-500"
                                            onClick={() => setDeleteId(s.id)}
                                        >
                                            <Trash2 className="h-3.5 w-3.5" />
                                        </Button>
                                    </TableCell>
                                </TableRow>
                            ))}
                            {subs.length === 0 && (
                                <TableRow>
                                    <TableCell colSpan={6} className="py-8 text-center text-muted-foreground">
                                        暂无订阅，点击右上角添加
                                    </TableCell>
                                </TableRow>
                            )}
                        </TableBody>
                    </Table>
                </CardContent>
            </Card>

            <Dialog open={dialog} onOpenChange={setDialog}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>{editing ? "编辑订阅" : "添加订阅"}</DialogTitle>
                    </DialogHeader>
                    <div className="space-y-3">
                        <div className="space-y-1">
                            <Label>名称</Label>
                            <Input value={name} onChange={e => setName(e.target.value)} placeholder="如：主订阅" />
                        </div>
                        <div className="space-y-1">
                            <Label>订阅链接</Label>
                            <Input
                                value={url}
                                onChange={e => setUrl(e.target.value)}
                                type="password"
                                autoComplete="off"
                                placeholder={editing ? "留空保留当前订阅地址" : "https://…"}
                            />
                        </div>
                        <label className="block space-y-1 text-sm">订阅格式
                            <select className="block h-9 w-full rounded-md border bg-background px-2"
                                value={format} onChange={e => setFormat(e.target.value as Subscription["format"])}>
                                <option value="auto">自动识别</option>
                                <option value="clash">Clash YAML</option>
                                <option value="uri">代理 URI 列表</option>
                            </select>
                        </label>
                        <div className="space-y-1">
                            <Label>自动更新间隔（分钟，0 跟随全局）</Label>
                            <Input
                                type="number"
                                value={autoUpdate}
                                onChange={e => setAutoUpdate(Number(e.target.value))}
                            />
                        </div>
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setDialog(false)}>
                            取消
                        </Button>
                        <Button onClick={save} disabled={saving}>{saving ? "保存中…" : "保存"}</Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            <AlertDialog open={deleteId !== null} onOpenChange={o => !o && setDeleteId(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>删除订阅</AlertDialogTitle>
                        <AlertDialogDescription>
                            将删除订阅和所属节点。网关会在有可用候选时迁移受影响的会话。
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>取消</AlertDialogCancel>
                        <AlertDialogAction onClick={() => deleteId && void remove(deleteId)}>删除</AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}
