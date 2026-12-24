import { useEffect, useRef, useState } from "react";

import { appendTransferSample, transferRate, transferStallMs, type TransferSample } from "./runPresentation";

/**
 * Observes a byte counter over time and reports a smoothed transfer rate. The rate drops to zero
 * once the counter has not moved for a while, instead of freezing at the last burst.
 */
export function useTransferRate(key: string | number, bytes: number, active: boolean) {
  const [rate, setRate] = useState<number | null>(null);
  const samples = useRef<TransferSample[]>([]);

  useEffect(() => {
    samples.current = [];
    setRate(null);
  }, [key, active]);

  useEffect(() => {
    if (!active) return;
    samples.current = appendTransferSample(samples.current, { at: Date.now(), bytes });
    setRate(transferRate(samples.current));
  }, [key, active, bytes]);

  useEffect(() => {
    if (!active) return;
    const timer = window.setInterval(() => {
      const last = samples.current[samples.current.length - 1];
      if (last && Date.now() - last.at > transferStallMs) setRate(0);
    }, 1000);
    return () => window.clearInterval(timer);
  }, [key, active]);

  return rate;
}
