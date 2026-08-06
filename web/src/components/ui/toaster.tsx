import { CheckCircle2, XCircle } from "lucide-react";
import { useToast } from "./use-toast";

// Toaster 渲染 toast 视口；ToastProvider 由 main.tsx 包裹整个应用
export function Toaster() {
    const { toasts, dismiss } = useToast();
    return (
        <div className="fixed bottom-4 right-4 z-[100] flex w-full max-w-sm flex-col gap-2">
            {toasts.map(t => (
                <div
                    key={t.id}
                    onClick={() => dismiss(t.id)}
                    className={`pointer-events-auto flex cursor-pointer items-start gap-3 rounded-lg border bg-background p-4 shadow-lg ${
                        t.variant === "destructive" ? "border-red-200" : "border-border"
                    }`}
                >
                    {t.variant === "destructive" ?
                        <XCircle className="mt-0.5 h-5 w-5 shrink-0 text-red-500" />
                    :   <CheckCircle2 className="mt-0.5 h-5 w-5 shrink-0 text-emerald-500" />}
                    <div className="grid gap-1">
                        {t.title && <div className="text-sm font-semibold">{t.title}</div>}
                        {t.description && <div className="text-sm text-muted-foreground">{t.description}</div>}
                    </div>
                </div>
            ))}
        </div>
    );
}
