import { useCallback, useEffect, useState } from "react";
import { Plus, Trash2, Power, KeyRound } from "lucide-react";
import { api, errMsg } from "@/api/client";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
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

interface AdminRow {
    id: number;
    username: string;
    role: string;
    enabled: boolean;
    self: boolean;
}

export default function AdminsPage() {
    const [admins, setAdmins] = useState<AdminRow[]>([]);
    const [dialog, setDialog] = useState(false);
    const [username, setUsername] = useState("");
    const [password, setPassword] = useState("");
    const [delId, setDelId] = useState<number | null>(null);
    const [reset, setReset] = useState<AdminRow | null>(null);
    const [newPassword, setNewPassword] = useState("");
    const [busy, setBusy] = useState(false);
    const { toast } = useToast();

    const load = useCallback(async () => {
        try {
            setAdmins((await api.get("/api/admin/admins")).data);
        } catch (e) {
            toast({ variant: "destructive", title: "加载失败", description: errMsg(e) });
        }
    }, [toast]);

    useEffect(() => {
        void load();
    }, [load]);

    const passwordOK = (value: string) => {
        const length = new TextEncoder().encode(value).length;
        return length >= 12 && length <= 72 && value.trim().length > 0;
    };

    const create = async () => {
        if (busy || !passwordOK(password)) return;
        setBusy(true);
        try {
            await api.post("/api/admin/admins", { username, password });
            toast({ title: "管理员已创建" });
            setDialog(false);
            setUsername("");
            setPassword("");
            void load();
        } catch (reason) {
            toast({ variant: "destructive", title: "创建失败", description: errMsg(reason) });
        } finally {
            setBusy(false);
        }
    };

    const resetPassword = async () => {
        if (!reset || busy || !passwordOK(newPassword)) return;
        setBusy(true);
        try {
            await api.put(`/api/admin/admins/${reset.id}`, { password: newPassword });
            toast({ title: "密码已更新，原有会话已结束" });
            setReset(null);
            setNewPassword("");
            void load();
        } catch (reason) {
            toast({ variant: "destructive", title: "密码更新失败", description: errMsg(reason) });
        } finally {
            setBusy(false);
        }
    };

    const toggle = async (a: AdminRow) => {
        try {
            await api.put(`/api/admin/admins/${a.id}`, { enabled: !a.enabled });
            void load();
        } catch (e) {
            toast({ variant: "destructive", title: "操作失败", description: errMsg(e) });
        }
    };

    const remove = async () => {
        if (delId == null) return;
        try {
            await api.delete(`/api/admin/admins/${delId}`);
            toast({ title: "已删除" });
            setDelId(null);
            void load();
        } catch (e) {
            toast({ variant: "destructive", title: "删除失败", description: errMsg(e) });
        }
    };

    return (
        <div className="space-y-4">
            <div className="flex items-center justify-between">
                <h2 className="text-xl font-semibold tracking-tight">账号管理</h2>
                <Button onClick={() => setDialog(true)}>
                    <Plus className="h-4 w-4" /> 新增管理员
                </Button>
            </div>
            <Card>
                <CardHeader>
                    <CardTitle className="text-base">管理员列表（至少保留一个启用账号）</CardTitle>
                </CardHeader>
                <CardContent>
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>用户名</TableHead>
                                <TableHead>角色</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {admins.map(a => (
                                <TableRow key={a.id}>
                                    <TableCell className="font-medium">{a.username}</TableCell>
                                    <TableCell>{a.role}</TableCell>
                                    <TableCell>
                                        <Badge variant={a.enabled ? "success" : "secondary"}>
                                            {a.enabled ? "启用" : "停用"}
                                        </Badge>
                                    </TableCell>
                                    <TableCell className="text-right">
                                        <Button size="sm" variant="ghost" aria-label="重置密码" onClick={() => {
                                            setNewPassword("");
                                            setReset(a);
                                        }}>
                                            <KeyRound className="h-3.5 w-3.5" />
                                        </Button>
                                        <Button size="sm" variant="ghost" aria-label={a.enabled ? "停用管理员" : "启用管理员"} onClick={() => void toggle(a)}>
                                            <Power className="h-3.5 w-3.5" />
                                        </Button>
                                        <Button
                                            size="sm"
                                            variant="ghost"
                                            className="text-red-500"
                                            disabled={a.self}
                                            aria-label="删除管理员"
                                            onClick={() => setDelId(a.id)}
                                        >
                                            <Trash2 className="h-3.5 w-3.5" />
                                        </Button>
                                    </TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                </CardContent>
            </Card>

            <Dialog open={dialog} onOpenChange={setDialog}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>新增管理员</DialogTitle>
                    </DialogHeader>
                    <div className="space-y-3">
                        <div className="space-y-1">
                            <Label>用户名</Label>
                            <Input value={username} onChange={e => setUsername(e.target.value)} />
                        </div>
                        <div className="space-y-1">
                            <Label>密码（12 到 72 字节）</Label>
                            <Input type="password" autoComplete="new-password" value={password} onChange={e => setPassword(e.target.value)} />
                        </div>
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setDialog(false)}>
                            取消
                        </Button>
                        <Button onClick={create} disabled={busy || !username.trim() || !passwordOK(password)}>创建</Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            <Dialog open={reset !== null} onOpenChange={open => { if (!open && !busy) { setReset(null); setNewPassword(""); } }}>
                <DialogContent>
                    <DialogHeader><DialogTitle>重置 {reset?.username} 的密码</DialogTitle></DialogHeader>
                    <label className="block text-sm">新密码（12 到 72 字节）
                        <Input type="password" autoComplete="new-password" value={newPassword} onChange={e => setNewPassword(e.target.value)} />
                    </label>
                    <DialogFooter>
                        <Button variant="outline" disabled={busy} onClick={() => { setReset(null); setNewPassword(""); }}>取消</Button>
                        <Button disabled={busy || !passwordOK(newPassword)} onClick={resetPassword}>更新密码</Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
            <AlertDialog open={delId !== null} onOpenChange={o => !o && setDelId(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>删除管理员</AlertDialogTitle>
                        <AlertDialogDescription>不可恢复。若为唯一启用账号将被拒绝。</AlertDialogDescription>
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
