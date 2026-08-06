// 轻量 toast 状态管理（简化版 shadcn toast）
import * as React from "react";

export interface Toast {
    id: string;
    title?: string;
    description?: string;
    variant?: "default" | "destructive";
}

interface ToastContextValue {
    toasts: Toast[];
    toast: (t: Omit<Toast, "id">) => void;
    dismiss: (id: string) => void;
}

const ToastContext = React.createContext<ToastContextValue | null>(null);

export function ToastProvider({ children }: { children: React.ReactNode }) {
    const [toasts, setToasts] = React.useState<Toast[]>([]);

    const toast = React.useCallback((t: Omit<Toast, "id">) => {
        const id = Math.random().toString(36).slice(2);
        setToasts(prev => [...prev, { ...t, id }]);
        setTimeout(() => {
            setToasts(prev => prev.filter(x => x.id !== id));
        }, 4000);
    }, []);

    const dismiss = React.useCallback((id: string) => {
        setToasts(prev => prev.filter(x => x.id !== id));
    }, []);

    return <ToastContext.Provider value={{ toasts, toast, dismiss }}>{children}</ToastContext.Provider>;
}

export function useToast() {
    const ctx = React.useContext(ToastContext);
    if (!ctx) throw new Error("useToast 必须在 ToastProvider 内使用");
    return ctx;
}
