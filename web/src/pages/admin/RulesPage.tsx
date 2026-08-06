import { useEffect, useState } from "react";
import { Save } from "lucide-react";
import { api, errMsg } from "@/api/client";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { useToast } from "@/components/ui/use-toast";

const RULE_CHAIN_HELP = `规则匹配顺序（自上而下，首条命中生效）：
① 系统直连白名单（内网/本地，自动生成，无需编辑）
② 管理员规则（下方编辑区，优先级高于员工分配）
③ 员工分配规则（按源 IP 自动生成，每员工一条）
④ 兜底 MATCH,GLOBAL（自动选最优在线节点）

写法示例（Clash 风格，每行一条）：
  DOMAIN-SUFFIX,google.com,DIRECT
  DOMAIN-KEYWORD,github,DIRECT
  IP-CIDR,10.0.0.0/8,DIRECT`;

export default function RulesPage() {
    const [content, setContent] = useState("");
    const [savedBy, setSavedBy] = useState("");
    const [savedAt, setSavedAt] = useState<string | null>(null);
    const [saving, setSaving] = useState(false);
    const { toast } = useToast();

    useEffect(() => {
        api.get("/api/admin/rules")
            .then(r => {
                setContent(r.data.content ?? "");
                setSavedBy(r.data.updatedBy ?? "");
                setSavedAt(r.data.updatedAt ?? null);
            })
            .catch(e => toast({ variant: "destructive", title: "加载失败", description: errMsg(e) }));
    }, [toast]);

    const save = async () => {
        setSaving(true);
        try {
            await api.put("/api/admin/rules", { content });
            toast({ title: "规则已保存", description: "已校验并热重载，存量连接不受影响" });
        } catch (e) {
            toast({ variant: "destructive", title: "保存失败（校验未通过）", description: errMsg(e) });
        } finally {
            setSaving(false);
        }
    };

    return (
        <div className="space-y-4">
            <div className="flex items-center justify-between">
                <h2 className="text-xl font-semibold tracking-tight">规则配置</h2>
                <Button onClick={save} disabled={saving}>
                    <Save className="h-4 w-4" /> {saving ? "保存中…" : "保存并热重载"}
                </Button>
            </div>
            {savedBy && (
                <p className="text-sm text-muted-foreground">
                    最近修改：{savedBy}（{savedAt ? new Date(savedAt).toLocaleString() : ""}）
                </p>
            )}
            <Card>
                <CardHeader>
                    <CardTitle className="text-base">规则链说明</CardTitle>
                </CardHeader>
                <CardContent>
                    <pre className="whitespace-pre-wrap rounded bg-muted p-3 text-xs leading-relaxed text-muted-foreground">
                        {RULE_CHAIN_HELP}
                    </pre>
                </CardContent>
            </Card>
            <Card>
                <CardHeader>
                    <CardTitle className="text-base">规则文本（Clash 风格）</CardTitle>
                </CardHeader>
                <CardContent>
                    <textarea
                        className="min-h-[320px] w-full rounded-md border border-input bg-transparent p-3 font-mono text-sm focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
                        value={content}
                        onChange={e => setContent(e.target.value)}
                        placeholder={"# 在此输入规则，每行一条\n# 例如：\n# DOMAIN-SUFFIX,internal.corp,DIRECT"}
                        spellCheck={false}
                    />
                </CardContent>
            </Card>
        </div>
    );
}
