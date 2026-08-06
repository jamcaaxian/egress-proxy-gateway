import { useCallback, useEffect, useState } from "react";
import { Plus, RefreshCw, Trash2 } from "lucide-react";
import { api, errMsg, type Subscription } from "@/api/client";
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
    const [subs, setSubs] = useState<Subscription[]>([]);
    const [dialog, setDialog] = useState(false);
    const [name, setName] = useState("");
    const [url, setUrl] = useState("");
    const [autoUpdate, setAutoUpdate] = useState(360);
    const [updatingId, setUpdatingId] = useState<number | null>(null);
    const [deleteId, setDeleteId] = useState<number | null>(null);
    const { toast } = useToast();

    const load = useCallback(async () => {
        try {
            setSubs((await api.get("/api/admin/subscriptions")).data);
        } catch (e) {
            toast({ variant: "destructive", title: "加载失败", description: errMsg(e) });
        }
    }, [toast]);

    useEffect(() => {
        void load();
    }, [load]);

    const create = async () => {
        if (!url) return toast({ variant: "destructive", title: "URL 不能为空" });
        try {
            await api.post("/api/admin/subscriptions", { name, url, autoUpdateMinutes: autoUpdate });
            toast({ title: "订阅已添加" });
            setDialog(false);
            setName("");
            setUrl("");
            void load();
        } catch (e) {
            toast({ variant: "destructive", title: "添加失败", description: errMsg(e) });
        }
    };

    const update = async (id: number) => {
        setUpdatingId(id);
        try {
            const r = await api.post(`/api/admin/subscriptions/${id}/update`);
            toast({ title: "更新完成", description: `新增 ${r.data.added} 个节点` });
            void load();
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
            void load();
        } catch (e) {
            toast({ variant: "destructive", title: "删除失败", description: errMsg(e) });
        }
    };

    return (
        <div className="space-y-4">
            <div className="flex items-center justify-between">
                <h2 className="text-xl font-semibold tracking-tight">订阅管理</h2>
                <Button onClick={() => setDialog(true)}>
                    <Plus className="h-4 w-4" /> 添加订阅
                </Button>
            </div>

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
                                    <TableCell className="font-medium">{s.name}</TableCell>
                                    <TableCell>
                                        <Badge variant={s.enabled ? "success" : "secondary"}>
                                            {s.enabled ? "启用" : "停用"}
                                        </Badge>
                                    </TableCell>
                                    <TableCell>{s.nodeCount}</TableCell>
                                    <TableCell>{s.autoUpdateMinutes} 分钟</TableCell>
                                    <TableCell className="text-muted-foreground">
                                        {s.lastUpdateAt ? new Date(s.lastUpdateAt).toLocaleString() : "从未"}
                                    </TableCell>
                                    <TableCell className="text-right">
                                        <Button
                                            size="sm"
                                            variant="outline"
                                            onClick={() => void update(s.id)}
                                            disabled={updatingId === s.id}
                                        >
                                            <RefreshCw
                                                className={`h-3.5 w-3.5 ${updatingId === s.id ? "animate-spin" : ""}`}
                                            />{" "}
                                            更新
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
                        <DialogTitle>添加订阅</DialogTitle>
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
                                placeholder="https://…（支持 Clash/URI 列表）"
                            />
                        </div>
                        <div className="space-y-1">
                            <Label>自动更新间隔（分钟）</Label>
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
                        <Button onClick={create}>添加</Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            <AlertDialog open={deleteId !== null} onOpenChange={o => !o && setDeleteId(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>删除订阅</AlertDialogTitle>
                        <AlertDialogDescription>
                            将同时删除其下全部节点，其上员工会自动迁移。此操作不可恢复。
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
