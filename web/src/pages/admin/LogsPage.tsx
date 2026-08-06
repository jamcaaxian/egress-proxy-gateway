import { useCallback, useEffect, useState } from "react";
import { api, type AuditLog } from "@/api/client";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";

const levelBadge: Record<string, { label: string; variant: "success" | "warning" | "destructive" | "secondary" }> = {
    info: { label: "INFO", variant: "success" },
    warn: { label: "WARN", variant: "warning" },
    error: { label: "ERROR", variant: "destructive" }
};

export default function LogsPage() {
    const [logs, setLogs] = useState<AuditLog[]>([]);
    const [total, setTotal] = useState(0);
    const [page, setPage] = useState(1);
    const [keyword, setKeyword] = useState("");
    const [level, setLevel] = useState("");
    const pageSize = 20;

    const load = useCallback(async () => {
        const params: Record<string, string | number> = { page, pageSize };
        if (keyword) params.keyword = keyword;
        if (level) params.level = level;
        const r = await api.get("/api/admin/logs", { params });
        setLogs(r.data.logs);
        setTotal(r.data.total);
    }, [page, keyword, level]);

    useEffect(() => {
        void load();
    }, [load]);

    const pages = Math.max(1, Math.ceil(total / pageSize));

    return (
        <div className="space-y-4">
            <h2 className="text-xl font-semibold tracking-tight">操作日志</h2>
            <div className="flex items-center gap-2">
                <Input
                    className="w-56"
                    placeholder="搜索关键字"
                    value={keyword}
                    onChange={e => {
                        setKeyword(e.target.value);
                        setPage(1);
                    }}
                />
                <select
                    className="h-9 rounded-md border border-input bg-background px-3 text-sm"
                    value={level}
                    onChange={e => {
                        setLevel(e.target.value);
                        setPage(1);
                    }}
                >
                    <option value="">全部级别</option>
                    <option value="info">INFO</option>
                    <option value="warn">WARN</option>
                    <option value="error">ERROR</option>
                </select>
            </div>
            <Card>
                <CardHeader>
                    <CardTitle className="text-base">共 {total} 条（保留 30 天）</CardTitle>
                </CardHeader>
                <CardContent>
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>时间</TableHead>
                                <TableHead>级别</TableHead>
                                <TableHead>操作者</TableHead>
                                <TableHead>动作</TableHead>
                                <TableHead>详情</TableHead>
                                <TableHead>结果</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {logs.map(l => {
                                const lb = levelBadge[l.level] ?? levelBadge.info;
                                return (
                                    <TableRow key={l.id}>
                                        <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                                            {new Date(l.ts).toLocaleString()}
                                        </TableCell>
                                        <TableCell>
                                            <Badge variant={lb.variant}>{lb.label}</Badge>
                                        </TableCell>
                                        <TableCell className="font-mono text-xs">{l.actor}</TableCell>
                                        <TableCell className="text-xs">{l.action}</TableCell>
                                        <TableCell className="max-w-[260px] truncate text-xs">{l.detail}</TableCell>
                                        <TableCell className="text-xs">{l.result}</TableCell>
                                    </TableRow>
                                );
                            })}
                        </TableBody>
                    </Table>
                    <div className="mt-4 flex items-center justify-between">
                        <Button size="sm" variant="outline" disabled={page <= 1} onClick={() => setPage(page - 1)}>
                            上一页
                        </Button>
                        <span className="text-sm text-muted-foreground">
                            第 {page} / {pages} 页
                        </span>
                        <Button size="sm" variant="outline" disabled={page >= pages} onClick={() => setPage(page + 1)}>
                            下一页
                        </Button>
                    </div>
                </CardContent>
            </Card>
        </div>
    );
}
