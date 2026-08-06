import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
    AlertTriangle,
    CheckCircle2,
    HelpCircle,
    Download,
    RefreshCw,
    Activity,
    Globe,
    Monitor,
    Apple,
    Terminal,
    MousePointerClick
} from "lucide-react";
import { api, errMsg, type ExitIPs, type NodeView, type SiteConfig } from "@/api/client";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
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
import { cn } from "@/lib/utils";

type DetectState = "checking" | "configured" | "notConfigured" | "unknown";

export default function EmployeePage() {
    const [site, setSite] = useState<SiteConfig | null>(null);
    const [detect, setDetect] = useState<DetectState>("checking");
    const [nodes, setNodes] = useState<NodeView[]>([]);
    const [current, setCurrent] = useState<NodeView | null>(null);
    const [testResults, setTestResults] = useState<{ url: string; ok: boolean; ms: number }[] | null>(null);
    const [testing, setTesting] = useState(false);
    const [switching, setSwitching] = useState(false);
    const [confirmScript, setConfirmScript] = useState<{ os: string; label: string } | null>(null);
    const { toast } = useToast();
    const loaded = useRef(false);

    const detectProxy = useCallback(async (siteCfg: SiteConfig) => {
        setDetect("checking");
        // 1) 获取已知节点出口 IP 集合
        let exitIPs: ExitIPs | null = null;
        try {
            exitIPs = (await api.get("/api/exit-ips")).data;
        } catch {
            /* 忽略 */
        }
        const known = new Set((exitIPs?.nodeExitIPs ?? []).map(x => x.trim()).filter(Boolean));

        // 2) 依次尝试探测目标（受系统代理影响）
        const targets = siteCfg.probeTargets.length ? siteCfg.probeTargets : ["https://api.ipify.org?format=json"];
        for (const target of targets) {
            try {
                const ctrl = new AbortController();
                const timer = setTimeout(() => ctrl.abort(), 8000);
                const resp = await fetch(target, { signal: ctrl.signal });
                clearTimeout(timer);
                if (!resp.ok) continue;
                const text = (await resp.text()).trim().replace(/^"|"$/g, "");
                if (known.has(text)) {
                    setDetect("configured");
                    return;
                }
                setDetect("notConfigured");
                return;
            } catch {
                continue;
            }
        }
        setDetect("unknown");
    }, []);

    const load = useCallback(async () => {
        try {
            const [siteResp, nodesResp, curResp] = await Promise.all([
                api.get("/api/site-config"),
                api.get("/api/nodes"),
                api.get("/api/current")
            ]);
            const siteCfg = siteResp.data as SiteConfig;
            setSite(siteCfg);
            setNodes(nodesResp.data as NodeView[]);
            setCurrent(curResp.data.node);
            await detectProxy(siteCfg);
        } catch (e) {
            setDetect("unknown");
        }
    }, [detectProxy]);

    useEffect(() => {
        if (!loaded.current) {
            loaded.current = true;
            void load();
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    const os = useMemo(() => {
        const p = navigator.platform.toLowerCase();
        if (p.includes("win")) return "windows";
        if (p.includes("mac")) return "mac";
        if (p.includes("linux")) return "linux";
        return "windows";
    }, []);

    const handleDownload = async (osName: string, format?: string) => {
        try {
            const resp = await api.get(`/api/download-script/${osName}`, {
                params: format ? { format } : {},
                responseType: "blob"
            });
            const url = URL.createObjectURL(resp.data);
            const a = document.createElement("a");
            a.href = url;
            a.download = (resp.headers["content-disposition"]?.match(/filename="?([^"]+)"?/) ?? [null, "set-proxy"])[1];
            a.click();
            URL.revokeObjectURL(url);
            toast({ title: "脚本已下载", description: "请按下载说明执行配置" });
        } catch (e) {
            toast({ variant: "destructive", title: "下载失败", description: errMsg(e) });
        }
    };

    const handleSwitch = async () => {
        setSwitching(true);
        try {
            const resp = await api.post("/api/switch");
            const node = resp.data.node as NodeView | null;
            setCurrent(node);
            setNodes(prev => prev.map(n => ({ ...n, current: node ? n.id === node.id : false })));
            toast({ title: "切换成功", description: node ? `当前节点：${node.name}` : undefined });
        } catch (e) {
            toast({ variant: "destructive", title: "切换失败", description: errMsg(e) });
        } finally {
            setSwitching(false);
        }
    };

    const handleTest = async () => {
        if (!site) return;
        setTesting(true);
        setTestResults(null);
        const results: { url: string; ok: boolean; ms: number }[] = [];
        for (const target of site.testTargets) {
            const start = performance.now();
            try {
                const ctrl = new AbortController();
                const timer = setTimeout(() => ctrl.abort(), 10000);
                await fetch(target, { mode: "no-cors", signal: ctrl.signal });
                clearTimeout(timer);
                // no-cors 下无法读状态，只要未抛异常即认为可达
                results.push({ url: target, ok: true, ms: Math.round(performance.now() - start) });
            } catch {
                results.push({ url: target, ok: false, ms: Math.round(performance.now() - start) });
            }
        }
        setTestResults(results);
        setTesting(false);
    };

    const statusMeta: Record<DetectState, { text: string; cls: string; icon: React.ReactNode }> = {
        checking: {
            text: "正在检测代理状态…",
            cls: "bg-slate-100 border-slate-300 text-slate-600",
            icon: <RefreshCw className="h-5 w-5 animate-spin" />
        },
        configured: {
            text: current ? `代理已启用，当前分配节点：${current.name}` : "代理已启用",
            cls: "bg-emerald-50 border-emerald-300 text-emerald-800",
            icon: <CheckCircle2 className="h-5 w-5" />
        },
        notConfigured: {
            text: "您尚未配置系统代理，请按下方教程设置，或使用一键脚本。",
            cls: "bg-amber-50 border-amber-300 text-amber-800",
            icon: <AlertTriangle className="h-5 w-5" />
        },
        unknown: {
            text: "无法判定代理状态（探测服务不可达），请直接按教程配置。",
            cls: "bg-slate-100 border-slate-300 text-slate-600",
            icon: <HelpCircle className="h-5 w-5" />
        }
    };

    const st = statusMeta[detect];

    return (
        <div className="min-h-screen bg-slate-50">
            {/* 顶部横幅 */}
            <div className={cn("flex items-center gap-3 border-b px-6 py-4", st.cls)}>
                {st.icon}
                <span className="font-medium">{st.text}</span>
                <div className="ml-auto flex items-center gap-2">
                    {detect === "configured" && (
                        <Button size="sm" variant="secondary" onClick={handleTest} disabled={testing}>
                            <Activity className="h-4 w-4" /> {testing ? "测试中…" : "测试连通性"}
                        </Button>
                    )}
                    <Button size="sm" variant="outline" onClick={() => void load()}>
                        <RefreshCw className="h-4 w-4" /> 重新检测
                    </Button>
                </div>
            </div>

            <div className="mx-auto max-w-5xl space-y-6 p-6">
                {/* 连通性测试结果 */}
                {testResults && (
                    <Card>
                        <CardHeader>
                            <CardTitle className="text-base">连通性测试结果</CardTitle>
                        </CardHeader>
                        <CardContent className="space-y-2">
                            {testResults.map(r => (
                                <div
                                    key={r.url}
                                    className="flex items-center justify-between rounded border px-3 py-2 text-sm"
                                >
                                    <span className="flex items-center gap-2">
                                        <Globe className="h-4 w-4" /> {r.url}
                                    </span>
                                    <span className={r.ok ? "text-emerald-600" : "text-red-500"}>
                                        {r.ok ? `✓ 可达（${r.ms}ms）` : `✗ 超时（${r.ms}ms）`}
                                    </span>
                                </div>
                            ))}
                        </CardContent>
                    </Card>
                )}

                {/* 节点列表 */}
                <Card>
                    <CardHeader className="flex-row items-center justify-between space-y-0">
                        <div>
                            <CardTitle className="text-base">可用节点</CardTitle>
                            <CardDescription>共 {nodes.length} 个节点，当前使用节点已高亮</CardDescription>
                        </div>
                        <Button onClick={handleSwitch} disabled={switching || nodes.length === 0}>
                            <MousePointerClick className="h-4 w-4" />
                            {switching ? "切换中…" : "这个节点不好用，我想换一个"}
                        </Button>
                    </CardHeader>
                    <CardContent>
                        <div className="grid gap-2 sm:grid-cols-2">
                            {nodes.map(n => (
                                <div
                                    key={n.id}
                                    className={cn(
                                        "flex items-center justify-between rounded-lg border px-4 py-3",
                                        n.current ? "border-primary bg-primary/5" : "border-border"
                                    )}
                                >
                                    <div className="min-w-0">
                                        <div className="flex items-center gap-2">
                                            <span className="truncate text-sm font-medium">{n.name}</span>
                                            {n.current && <Badge>当前使用</Badge>}
                                        </div>
                                        <div className="mt-1 flex items-center gap-3 text-xs text-muted-foreground">
                                            {n.status === "online" && (
                                                <>
                                                    <span className="flex items-center gap-1 text-emerald-600">
                                                        <span className="h-2 w-2 rounded-full bg-emerald-500" />
                                                        在线
                                                    </span>
                                                    <span>{n.latencyMs} ms</span>
                                                </>
                                            )}
                                            {n.status === "probing" && (
                                                <span className="flex items-center gap-1 text-amber-600">
                                                    <span className="h-2 w-2 rounded-full bg-amber-400" />
                                                    测试中
                                                </span>
                                            )}
                                            {n.status === "down" && (
                                                <span className="flex items-center gap-1 text-red-500">
                                                    <span className="h-2 w-2 rounded-full bg-red-500" />
                                                    失效
                                                </span>
                                            )}
                                        </div>
                                    </div>
                                </div>
                            ))}
                        </div>
                    </CardContent>
                </Card>

                {/* 配置教程 */}
                <Card>
                    <CardHeader>
                        <CardTitle className="text-base">如何配置系统代理</CardTitle>
                        <CardDescription>
                            将系统代理指向{" "}
                            <Badge variant="secondary">
                                {site ? `${site.gatewayIP}:${site.proxyPort}` : "网关IP:7890"}
                            </Badge>
                            ，即可通过网关访问外网
                        </CardDescription>
                    </CardHeader>
                    <CardContent>
                        <Tabs defaultValue={os}>
                            <TabsList className="grid w-full grid-cols-4">
                                <TabsTrigger value="windows">
                                    <Monitor className="mr-1 h-4 w-4" />
                                    Windows
                                </TabsTrigger>
                                <TabsTrigger value="mac">
                                    <Apple className="mr-1 h-4 w-4" />
                                    macOS
                                </TabsTrigger>
                                <TabsTrigger value="linux">
                                    <Terminal className="mr-1 h-4 w-4" />
                                    Linux
                                </TabsTrigger>
                                <TabsTrigger value="browser">
                                    <Globe className="mr-1 h-4 w-4" />
                                    浏览器
                                </TabsTrigger>
                            </TabsList>
                            <TabsContent value="windows">
                                <Steps
                                    steps={[
                                        "打开「设置」→「网络和 Internet」→「代理」",
                                        "在「手动设置代理」处打开开关",
                                        `地址填写 ${site?.gatewayIP ?? "网关IP"}，端口填写 ${site?.proxyPort ?? "7890"}`,
                                        "点击「保存」，然后访问外网验证"
                                    ]}
                                />
                            </TabsContent>
                            <TabsContent value="mac">
                                <Steps
                                    steps={[
                                        "打开「系统偏好设置」→「网络」→「高级」→「代理」",
                                        "勾选「网页代理 (HTTP)」与「安全网页代理 (HTTPS)」",
                                        `服务器填写 ${site?.gatewayIP ?? "网关IP"}，端口填写 ${site?.proxyPort ?? "7890"}`,
                                        "点击「好」→「应用」"
                                    ]}
                                />
                            </TabsContent>
                            <TabsContent value="linux">
                                <Steps
                                    steps={[
                                        "GNOME：系统设置 → 网络 → 代理 → 手动",
                                        "KDE：系统设置 → 连接 → 代理 → 手动配置",
                                        `填写 HTTP/HTTPS 代理为 ${site ? `${site.gatewayIP}:${site.proxyPort}` : "网关IP:7890"}`,
                                        "或使用一键脚本（sh）配置环境变量"
                                    ]}
                                />
                            </TabsContent>
                            <TabsContent value="browser">
                                <Steps
                                    steps={[
                                        "Chrome/Edge/Firefox 默认跟随系统代理，完成上方系统配置即可",
                                        "需要精细化分流可安装 SwitchyOmega，代理服务器填",
                                        `${site ? `${site.gatewayIP}:${site.proxyPort}` : "网关IP:7890"}（协议 HTTP）`
                                    ]}
                                />
                            </TabsContent>
                        </Tabs>
                    </CardContent>
                </Card>

                {/* 一键脚本 */}
                <Card>
                    <CardHeader>
                        <CardTitle className="text-base">一键配置脚本</CardTitle>
                        <CardDescription>自动把系统代理配置为网关地址，省去手动设置</CardDescription>
                    </CardHeader>
                    <CardContent className="space-y-3">
                        <div className="flex flex-wrap gap-2">
                            <Button
                                variant="outline"
                                onClick={() =>
                                    setConfirmScript({ os: "windows", label: "Windows（.reg，推荐，作用于浏览器）" })
                                }
                            >
                                <Download className="h-4 w-4" /> Windows .reg
                            </Button>
                            <Button
                                variant="outline"
                                onClick={() => setConfirmScript({ os: "windows", label: "Windows（.bat，WinHTTP）" })}
                            >
                                <Download className="h-4 w-4" /> Windows .bat
                            </Button>
                            <Button
                                variant="outline"
                                onClick={() => setConfirmScript({ os: "mac", label: "macOS（.command）" })}
                            >
                                <Download className="h-4 w-4" /> macOS
                            </Button>
                            <Button
                                variant="outline"
                                onClick={() => setConfirmScript({ os: "linux", label: "Linux（.sh）" })}
                            >
                                <Download className="h-4 w-4" /> Linux
                            </Button>
                        </div>
                        <p className="text-xs text-muted-foreground">
                            安全提示：Windows SmartScreen / macOS 未签名提示属正常现象，请选择「仍要运行 / 允许」。
                            下载后将自动配置系统代理为 {site ? `${site.gatewayIP}:${site.proxyPort}` : "网关IP:7890"}。
                        </p>
                    </CardContent>
                </Card>
            </div>

            {/* 脚本下载确认弹窗 */}
            <AlertDialog open={!!confirmScript} onOpenChange={o => !o && setConfirmScript(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>确认下载配置脚本</AlertDialogTitle>
                        <AlertDialogDescription>
                            脚本将自动配置系统代理为 {site ? `${site.gatewayIP}:${site.proxyPort}` : "网关IP:7890"}
                            ，是否继续？
                            <div className="mt-2 rounded bg-muted p-2 text-xs">将下载：{confirmScript?.label}</div>
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>取消</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={() => {
                                const osName = confirmScript?.os ?? "windows";
                                void handleDownload(
                                    osName,
                                    osName === "windows" && confirmScript?.label.includes(".bat") ? "bat" : undefined
                                );
                                setConfirmScript(null);
                            }}
                        >
                            下载
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}

function Steps({ steps }: { steps: string[] }) {
    return (
        <ol className="mt-2 space-y-2">
            {steps.map((s, i) => (
                <li key={i} className="flex items-start gap-3 text-sm">
                    <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-primary/10 text-xs font-semibold text-primary">
                        {i + 1}
                    </span>
                    <span className="pt-0.5">{s}</span>
                </li>
            ))}
        </ol>
    );
}
