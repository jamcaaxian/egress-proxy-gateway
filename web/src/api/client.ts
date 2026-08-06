import axios from "axios";

// 后端 API 客户端：同源（经网关 web 端口），自动携带 cookie
export const api = axios.create({ baseURL: "", timeout: 30000, withCredentials: true });

// 统一错误提取
export function errMsg(e: unknown): string {
    if (axios.isAxiosError(e)) {
        const data = e.response?.data as { error?: string } | undefined;
        if (data?.error) return data.error;
        return e.message;
    }
    return String(e);
}

// ============ 类型（对齐后端 API） ============

export interface SiteConfig {
    gatewayIP: string;
    proxyPort: number;
    probeTargets: string[];
    testTargets: string[];
}

export interface ExitIPs {
    gatewayIP: string;
    nodeExitIPs: string[];
}

export interface NodeView {
    id: number;
    name: string;
    status: "online" | "probing" | "down";
    latencyMs: number;
    current?: boolean;
}

export interface NodeAdmin {
    id: number;
    name: string;
    server: string;
    port: number;
    protocol: string;
    weight: number;
    enabled: boolean;
    maintain: boolean;
    status: string;
    latencyMs: number;
    exitIp: string;
    failCount: number;
    source: string;
    remark: string;
    connectionCount: number;
    lastCheckAt: string;
}

export interface Subscription {
    id: number;
    name: string;
    url: string;
    format: string;
    enabled: boolean;
    autoUpdateMinutes: number;
    lastUpdateAt: string;
    nodeCount: number;
}

export interface ConnInfo {
    id: string;
    sourceIP: string;
    destHost: string;
    destPort: number;
    node: string;
    duration: string;
    upload: number;
    download: number;
    upRate: number;
    downRate: number;
    rule: string;
    rulePayload: string;
}

export interface AuditLog {
    id: number;
    ts: string;
    level: string;
    actor: string;
    action: string;
    detail: string;
    result: string;
}

export interface Stats {
    nodeCount: number;
    onlineNodes: number;
    downNodes: number;
    maintainNodes: number;
    activeSessions: number;
    connections: number;
    traffic: { uploadTotal: number; downloadTotal: number; upRate: number; downRate: number };
}

export interface SystemSettings {
    alpha: number;
    beta: number;
    gamma: number;
    switchCooldownSeconds: number;
    healthIntervalSeconds: number;
    healthTimeoutSeconds: number;
    failThreshold: number;
    healthUrl: string;
    probeTargets: string[];
    testTargets: string[];
    autoUpdateMinutes: number;
    sessionExpireHours: number;
    logRetentionDays: number;
    fallback: string;
    rebalanceEnabled: boolean;
}
