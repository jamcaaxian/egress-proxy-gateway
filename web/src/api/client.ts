import axios from "axios";

// 后端 API 客户端：同源（经网关 web 端口），自动携带 cookie
export const api = axios.create({ baseURL: "", timeout: 30000, withCredentials: true });

export const sessionExpiredEvent = "gateway-session-expired";

api.interceptors.response.use(response => response, error => {
    if (error.response?.status === 401 &&
        error.config?.url?.startsWith("/api/admin/") &&
        !error.config.url.endsWith("/login") &&
        !error.config.url.endsWith("/me")) {
        window.dispatchEvent(new Event(sessionExpiredEvent));
    }
    return Promise.reject(error);
});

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
    proxyAddress: string;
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
    configError: string;
    connectionCount: number;
    lastCheckAt: string | null;
}

export interface Subscription {
    id: number;
    name: string;
    host: string;
    format: "auto" | "clash" | "uri";
    enabled: boolean;
    autoUpdateMinutes: number;
    lastUpdateAt: string | null;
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
    ready: boolean;
    connectionCounts: Record<string, number>;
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
}
