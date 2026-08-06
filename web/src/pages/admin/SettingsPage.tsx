import { useEffect, useState } from "react";
import { Save } from "lucide-react";
import { api, errMsg, type SystemSettings } from "@/api/client";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useToast } from "@/components/ui/use-toast";

export default function SettingsPage() {
    const [s, setS] = useState<SystemSettings | null>(null);
    const [saving, setSaving] = useState(false);
    const { toast } = useToast();

    useEffect(() => {
        api.get("/api/admin/settings")
            .then(r => setS(r.data))
            .catch(e => toast({ variant: "destructive", title: "加载失败", description: errMsg(e) }));
    }, [toast]);

    const set = <K extends keyof SystemSettings>(k: K, v: SystemSettings[K]) => {
        if (s) setS({ ...s, [k]: v });
    };

    const save = async () => {
        if (!s) return;
        setSaving(true);
        try {
            await api.put("/api/admin/settings", s);
            toast({ title: "设置已保存", description: "即时生效（端口/HTTPS 等需重启项除外）" });
        } catch (e) {
            toast({ variant: "destructive", title: "保存失败", description: errMsg(e) });
        } finally {
            setSaving(false);
        }
    };

    if (!s) return <div className="text-muted-foreground">加载中…</div>;

    return (
        <div className="max-w-3xl space-y-4">
            <div className="flex items-center justify-between">
                <h2 className="text-xl font-semibold tracking-tight">系统设置</h2>
                <Button onClick={save} disabled={saving}>
                    <Save className="h-4 w-4" /> {saving ? "保存中…" : "保存"}
                </Button>
            </div>

            <Card>
                <CardHeader>
                    <CardTitle className="text-base">分配评分</CardTitle>
                </CardHeader>
                <CardContent className="grid grid-cols-3 gap-4">
                    <div className="space-y-1">
                        <Label>权重系数 α</Label>
                        <Input
                            type="number"
                            step="0.05"
                            value={s.alpha}
                            onChange={e => set("alpha", Number(e.target.value))}
                        />
                    </div>
                    <div className="space-y-1">
                        <Label>延迟系数 β</Label>
                        <Input
                            type="number"
                            step="0.05"
                            value={s.beta}
                            onChange={e => set("beta", Number(e.target.value))}
                        />
                    </div>
                    <div className="space-y-1">
                        <Label>连接数系数 γ</Label>
                        <Input
                            type="number"
                            step="0.05"
                            value={s.gamma}
                            onChange={e => set("gamma", Number(e.target.value))}
                        />
                    </div>
                    <div className="space-y-1">
                        <Label>切换冷却（秒）</Label>
                        <Input
                            type="number"
                            value={s.switchCooldownSeconds}
                            onChange={e => set("switchCooldownSeconds", Number(e.target.value))}
                        />
                    </div>
                    <div className="space-y-1">
                        <Label>兜底策略</Label>
                        <Select value={s.fallback} onValueChange={v => set("fallback", v)}>
                            <SelectTrigger>
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="GLOBAL">全局最优节点组</SelectItem>
                                <SelectItem value="DIRECT">直连</SelectItem>
                            </SelectContent>
                        </Select>
                    </div>
                </CardContent>
            </Card>

            <Card>
                <CardHeader>
                    <CardTitle className="text-base">健康检查</CardTitle>
                </CardHeader>
                <CardContent className="grid grid-cols-3 gap-4">
                    <div className="space-y-1">
                        <Label>间隔（秒）</Label>
                        <Input
                            type="number"
                            value={s.healthIntervalSeconds}
                            onChange={e => set("healthIntervalSeconds", Number(e.target.value))}
                        />
                    </div>
                    <div className="space-y-1">
                        <Label>超时（秒）</Label>
                        <Input
                            type="number"
                            value={s.healthTimeoutSeconds}
                            onChange={e => set("healthTimeoutSeconds", Number(e.target.value))}
                        />
                    </div>
                    <div className="space-y-1">
                        <Label>连续失败阈值</Label>
                        <Input
                            type="number"
                            value={s.failThreshold}
                            onChange={e => set("failThreshold", Number(e.target.value))}
                        />
                    </div>
                    <div className="col-span-3 space-y-1">
                        <Label>健康检查目标</Label>
                        <Input value={s.healthUrl} onChange={e => set("healthUrl", e.target.value)} />
                    </div>
                    <div className="col-span-3 space-y-1">
                        <Label>出口 IP 探测目标（每行一个）</Label>
                        <textarea
                            className="min-h-[80px] w-full rounded-md border border-input bg-transparent p-2 font-mono text-sm"
                            value={s.probeTargets.join("\n")}
                            onChange={e =>
                                set(
                                    "probeTargets",
                                    e.target.value
                                        .split("\n")
                                        .map(x => x.trim())
                                        .filter(Boolean)
                                )
                            }
                        />
                    </div>
                    <div className="col-span-3 space-y-1">
                        <Label>员工端连通性测试目标（每行一个）</Label>
                        <textarea
                            className="min-h-[80px] w-full rounded-md border border-input bg-transparent p-2 font-mono text-sm"
                            value={s.testTargets.join("\n")}
                            onChange={e =>
                                set(
                                    "testTargets",
                                    e.target.value
                                        .split("\n")
                                        .map(x => x.trim())
                                        .filter(Boolean)
                                )
                            }
                        />
                    </div>
                </CardContent>
            </Card>

            <Card>
                <CardHeader>
                    <CardTitle className="text-base">其他</CardTitle>
                </CardHeader>
                <CardContent className="grid grid-cols-3 gap-4">
                    <div className="space-y-1">
                        <Label>订阅自动更新（分钟）</Label>
                        <Input
                            type="number"
                            value={s.autoUpdateMinutes}
                            onChange={e => set("autoUpdateMinutes", Number(e.target.value))}
                        />
                    </div>
                    <div className="space-y-1">
                        <Label>会话过期（小时）</Label>
                        <Input
                            type="number"
                            value={s.sessionExpireHours}
                            onChange={e => set("sessionExpireHours", Number(e.target.value))}
                        />
                    </div>
                    <div className="space-y-1">
                        <Label>日志保留（天）</Label>
                        <Input
                            type="number"
                            value={s.logRetentionDays}
                            onChange={e => set("logRetentionDays", Number(e.target.value))}
                        />
                    </div>
                </CardContent>
            </Card>
        </div>
    );
}
