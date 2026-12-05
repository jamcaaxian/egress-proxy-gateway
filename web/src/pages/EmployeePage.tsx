import { useCallback, useEffect, useMemo, useState } from "react";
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
import { useQuery } from "@/api/use-query";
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

type DetectState = "checking" | "matching" | "different" | "unknown";
type TestResult = { url: string; ok: boolean; ms: number; status: number };

function parseExitIP(text: string): string | undefined {
    let candidate: unknown = text.trim();
    try {
        const parsed = JSON.parse(candidate as string);
        candidate = typeof parsed === "string" ? parsed : parsed?.ip;
    } catch {
        // A probe may return a plain-text IP.
    }
    if (typeof candidate !== "string") return;
    const value = candidate.trim();
    if (value.includes(":") && /^[0-9a-f:.]+$/i.test(value)) {
        try {
            return new URL(`http://[${value}]/`).hostname.slice(1, -1);
        } catch {
            return;
        }
    }
    const parts = value.split(".");
    if (parts.length === 4 && parts.every(part => /^\d{1,3}$/.test(part) && Number(part) <= 255)) {
        return parts.map(Number).join(".");
    }
}

export default function EmployeePage() {
    const loadSite = useCallback(async (signal: AbortSignal) => {
        const [site, nodes] = await Promise.all([
            api.get<SiteConfig>("/api/site-config", { signal }),
            api.get<NodeView[]>("/api/nodes", { signal })
        ]);
        return { site: site.data, nodes: nodes.data };
    }, []);
    const { data, error, refresh } = useQuery(loadSite, 5000);
    const site = data?.site;
    const nodes = data?.nodes ?? [];
    const current = nodes.find(node => node.current);
    const targetsJSON = JSON.stringify(site?.probeTargets ?? []);
    const [detect, setDetect] = useState<DetectState>("checking");
    const [probeRun, setProbeRun] = useState(0);
    const [testResults, setTestResults] = useState<TestResult[] | null>(null);
    const [testing, setTesting] = useState(false);
    const [switching, setSwitching] = useState(false);
    const [confirmScript, setConfirmScript] = useState<{
        os: "windows" | "mac" | "linux";
        format?: "bat";
        label: string;
        scope: string;
    } | null>(null);
    const { toast } = useToast();

    useEffect(() => {
        const controller = new AbortController();
        const targets: string[] = JSON.parse(targetsJSON);
        const update = (result: DetectState) => {
            if (!controller.signal.aborted) setDetect(result);
        };
        const probe = async () => {
            update("checking");
            try {
                const { data } = await api.get<ExitIPs>("/api/exit-ips", { signal: controller.signal });
                const known = new Set((data.nodeExitIPs ?? []).map(parseExitIP).filter(Boolean));
                if (known.size) {
                    for (const target of targets) {
                        if (controller.signal.aborted) return;
                        try {
                            const response = await fetch(target, {
                                signal: AbortSignal.any([controller.signal, AbortSignal.timeout(4500)]),
                                credentials: "omit",
                                cache: "no-store"
                            });
                            if (!response.ok) continue;
                            const address = parseExitIP(await response.text());
                            if (address) {
                                update(known.has(address) ? "matching" : "different");
                                return;
                            }
                        } catch {
                            // Try the next configured probe.
                        }
                    }
                }
            } catch {
                // A temporarily unavailable probe cannot determine the route.
            }
            update("unknown");
        };
        if (targets.length) void probe(); else update("unknown");
        return () => controller.abort();
    }, [targetsJSON, probeRun]);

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
            document.body.append(a);
            a.click();
            a.remove();
            window.setTimeout(() => URL.revokeObjectURL(url), 1000);
            toast({ title: "脚本已下载", description: "请按下载说明执行配置" });
        } catch (e) {
            toast({ variant: "destructive", title: "下载失败", description: errMsg(e) });
        }
    };

    const handleSwitch = async () => {
        if (switching) return;
        setSwitching(true);
        try {
            const { data } = await api.post<{ node: NodeView }>("/api/switch");
            refresh();
            setProbeRun(run => run + 1);
            setTestResults(null);
            toast({ title: "切换成功", description: `新连接已分配到 ${data.node.name}` });
        } catch (error) {
            toast({ variant: "destructive", title: "切换失败", description: errMsg(error) });
        } finally {
            setSwitching(false);
        }
    };

    const handleTest = async () => {
        if (!site || !current || testing) return;
        setTesting(true);
        setTestResults(null);
        try {
            const { data } = await api.post<TestResult[]>("/api/connectivity");
            setTestResults(data);
        } catch (error) {
            toast({ variant: "destructive", title: "连通性测试失败", description: errMsg(error) });
        } finally {
            setTesting(false);
        }
    };

    const statusMeta: Record<DetectState, { text: string; cls: string; icon: React.ReactNode }> = {
        checking: {
            text: "正在检测代理状态…",
            cls: "bg-slate-100 border-slate-300 text-slate-600",
            icon: <RefreshCw className="h-5 w-5 animate-spin" />
        },
        matching: {
            text: "浏览器出口与已知节点一致",
            cls: "bg-emerald-50 border-emerald-300 text-emerald-800",
            icon: <CheckCircle2 className="h-5 w-5" />
        },
        different: {
            text: "浏览器出口与已知节点不同，请检查系统代理设置。",
            cls: "bg-amber-50 border-amber-300 text-amber-800",
            icon: <AlertTriangle className="h-5 w-5" />
        },
        unknown: {
            text: "暂时无法确认浏览器出口，请按下方教程配置后重试。",
            cls: "bg-slate-100 border-slate-300 text-slate-600",
            icon: <HelpCircle className="h-5 w-5" />
        }
    };

    const st = statusMeta[detect];

    return (
        <div className="min-h-screen bg-slate-50">
            {/* 顶部横幅 */}
            <div className={cn("flex flex-wrap items-center gap-3 border-b px-6 py-4", st.cls)}>
                {st.icon}
                <span className="font-medium">{st.text}</span>
                <div className="ml-auto flex items-center gap-2">
                    <Button size="sm" variant="secondary" onClick={handleTest} disabled={testing || !current || !site?.testTargets.length}>
                        <Activity className="h-4 w-4" /> {testing ? "测试中…" : "测试节点连通性"}
                    </Button>
                    <Button size="sm" variant="outline" onClick={() => { refresh(); setProbeRun(run => run + 1); }}>
                        <RefreshCw className="h-4 w-4" /> 重新检测
                    </Button>
                </div>
            </div>

            <div className="mx-auto max-w-5xl space-y-6 p-6">
                {error && <p role="alert" className="text-red-700">{error}</p>}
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
                                        {r.ok ? `✓ HTTP ${r.status}（${r.ms}ms）` : r.status ? `✗ HTTP ${r.status}` : "✗ 请求失败"}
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
                        <Button onClick={handleSwitch} disabled={switching || nodes.filter(node => node.status === "online").length <= (current ? 1 : 0)}>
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
                                {site ? `${site.proxyAddress}` : "网关IP:7890"}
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
                                        `填写 HTTP/HTTPS 代理为 ${site ? `${site.proxyAddress}` : "网关IP:7890"}`,
                                        "在 Bash 中运行 source ./set-proxy.sh，为从当前终端启动的兼容程序设置代理"
                                    ]}
                                />
                            </TabsContent>
                            <TabsContent value="browser">
                                <Steps
                                    steps={[
                                        "Chrome/Edge/Firefox 默认跟随系统代理，完成上方系统配置即可",
                                        "需要精细化分流可安装 SwitchyOmega，代理服务器填",
                                        `${site ? `${site.proxyAddress}` : "网关IP:7890"}（协议 HTTP）`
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
                        <CardDescription>按操作系统和应用选择配置脚本</CardDescription>
                    </CardHeader>
                    <CardContent className="space-y-3">
                        <div className="flex flex-wrap gap-2">
                            <Button
                                variant="outline"
                                onClick={() =>
                                    setConfirmScript({ os: "windows", label: "Windows .reg", scope: "设置当前用户的 Windows 系统代理。" })
                                }
                            >
                                <Download className="h-4 w-4" /> Windows .reg
                            </Button>
                            <Button
                                variant="outline"
                                onClick={() => setConfirmScript({ os: "windows", format: "bat", label: "Windows .bat", scope: "使用管理员权限设置 WinHTTP 代理。" })}
                            >
                                <Download className="h-4 w-4" /> Windows .bat
                            </Button>
                            <Button
                                variant="outline"
                                onClick={() => setConfirmScript({ os: "mac", label: "macOS .command", scope: "设置你选择的 macOS 网络服务的网页代理。" })}
                            >
                                <Download className="h-4 w-4" /> macOS
                            </Button>
                            <Button
                                variant="outline"
                                onClick={() => setConfirmScript({ os: "linux", label: "Linux .sh", scope: "在 Bash 中运行 source ./set-proxy.sh，为从当前终端启动的兼容应用设置代理。" })}
                            >
                                <Download className="h-4 w-4" /> Linux
                            </Button>
                        </div>
                        <p className="text-xs text-muted-foreground">
                            执行前请确认文件来自可信的网关。macOS 脚本会要求选择要修改的网络服务。
                            脚本使用的代理地址为 {site ? `${site.proxyAddress}` : "网关IP:7890"}。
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
                            {confirmScript?.scope} 代理地址为 {site?.proxyAddress ?? "网关IP:7890"}。
                        </AlertDialogDescription>
                        <p className="rounded bg-muted p-2 text-xs">{confirmScript?.label}</p>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>取消</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={() => {
                                if (confirmScript) void handleDownload(confirmScript.os, confirmScript.format);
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
