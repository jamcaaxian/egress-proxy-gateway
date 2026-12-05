import { useCallback, useEffect, useState } from "react";
import { errMsg } from "./client";

export function useQuery<T>(fetchData: (signal: AbortSignal) => Promise<T>, interval = 0, delay = 0) {
    const [revision, setRevision] = useState(0);
    const [data, setData] = useState<T>();
    const [error, setError] = useState("");
    const refresh = useCallback(() => setRevision(n => n + 1), []);

    useEffect(() => {
        const controller = new AbortController();
        let timer: ReturnType<typeof setTimeout> | undefined;
        const run = async () => {
            try {
                const value = await fetchData(controller.signal);
                if (controller.signal.aborted) return;
                setData(value);
                setError("");
            } catch (reason) {
                if (!controller.signal.aborted) setError(errMsg(reason));
            } finally {
                if (interval && !controller.signal.aborted) timer = setTimeout(run, interval);
            }
        };
        timer = setTimeout(run, delay);
        return () => {
            controller.abort();
            clearTimeout(timer);
        };
    }, [fetchData, interval, delay, revision]);

    return { data, error, refresh };
}
