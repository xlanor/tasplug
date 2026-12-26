import { useEffect, useState } from "react";
import type { Api, History, Range } from "./api";

export function useHistory(api: Api, topic: string, range: Range) {
  const [history, setHistory] = useState<History | null>(null);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let current = true;
    const load = async () => {
      try {
        const next = await api.history(topic, range);
        if (!current) return;
        setHistory(next);
        setFailed(false);
      } catch {
        if (current) setFailed(true);
      } finally {
        if (current) setLoading(false);
      }
    };
    setLoading(true);
    void load();
    const timer = setInterval(load, range === "1h" ? 15_000 : 60_000);
    return () => {
      current = false;
      clearInterval(timer);
    };
  }, [api, topic, range]);

  return { history, loading, failed };
}
