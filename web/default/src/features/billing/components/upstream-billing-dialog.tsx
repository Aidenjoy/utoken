/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { StatusBadge } from "@/components/status-badge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { formatLogQuota } from "@/lib/format";

import {
  createChannelUpstreamRecharge,
  fetchChannelUpstreamBilling,
  fetchChannelUpstreamRecharges,
  fetchChannelUpstreamReconciliations,
  reconcileChannelUpstreamBilling,
} from "../api";
import type { ChannelUpstreamReconcileResult } from "../types";
import { ChannelPricesDialog } from "./channel-prices-dialog";

interface UpstreamBillingDialogProps {
  channel: { id: number; name: string } | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

function formatTime(timestamp: number): string {
  if (!timestamp) return "-";
  return new Date(timestamp * 1000).toLocaleString();
}

/**
 * Upstream test-period balance center: persistent-counter status, recharge
 * ledger and stocktake-style reconciliation (compare first, then confirm;
 * a difference above the auto-estimated tolerance requires a note).
 */
export function UpstreamBillingDialog({
  channel,
  open,
  onOpenChange,
}: UpstreamBillingDialogProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const channelId = channel?.id ?? 0;

  const [rechargeAmount, setRechargeAmount] = useState("");
  const [rechargeNote, setRechargeNote] = useState("");
  const [recharging, setRecharging] = useState(false);
  const [actualBalance, setActualBalance] = useState("");
  const [reconcileNote, setReconcileNote] = useState("");
  const [preview, setPreview] = useState<ChannelUpstreamReconcileResult | null>(
    null,
  );
  const [reconciling, setReconciling] = useState(false);
  const [pricesOpen, setPricesOpen] = useState(false);

  useEffect(() => {
    if (open) {
      setRechargeAmount("");
      setRechargeNote("");
      setActualBalance("");
      setReconcileNote("");
      setPreview(null);
    }
  }, [open, channelId]);

  const { data: status, isLoading } = useQuery({
    queryKey: ["channel-upstream-billing", channelId],
    queryFn: async () => {
      const result = await fetchChannelUpstreamBilling(channelId);
      if (!result.success) {
        toast.error(result.message || t("Failed to load records"));
        return undefined;
      }
      return result.data;
    },
    enabled: open && channelId > 0,
  });

  const { data: recharges } = useQuery({
    queryKey: ["channel-upstream-recharges", channelId],
    queryFn: async () => {
      const result = await fetchChannelUpstreamRecharges(channelId);
      return result.data?.items ?? [];
    },
    enabled: open && channelId > 0,
  });

  const { data: reconciliations } = useQuery({
    queryKey: ["channel-upstream-reconciliations", channelId],
    queryFn: async () => {
      const result = await fetchChannelUpstreamReconciliations(channelId);
      return result.data?.items ?? [];
    },
    enabled: open && channelId > 0,
  });

  const invalidateBalance = () => {
    queryClient.invalidateQueries({
      queryKey: ["channel-upstream-billing", channelId],
    });
    queryClient.invalidateQueries({
      queryKey: ["channel-upstream-recharges", channelId],
    });
    queryClient.invalidateQueries({
      queryKey: ["channel-upstream-reconciliations", channelId],
    });
    queryClient.invalidateQueries({ queryKey: ["channel-billing-records"] });
  };

  const handleRecharge = async () => {
    const amount = Number(rechargeAmount);
    if (!Number.isFinite(amount) || amount <= 0) {
      toast.error(t("Amount must be a positive number"));
      return;
    }
    setRecharging(true);
    try {
      const result = await createChannelUpstreamRecharge(
        channelId,
        amount,
        rechargeNote.trim(),
      );
      if (!result.success) {
        toast.error(result.message || t("Failed to save"));
        return;
      }
      toast.success(t("Recharge recorded"));
      setRechargeAmount("");
      setRechargeNote("");
      setPreview(null);
      invalidateBalance();
    } catch {
      toast.error(t("Failed to save"));
    } finally {
      setRecharging(false);
    }
  };

  const parseActualBalance = (): number | null => {
    const actual = Number(actualBalance);
    if (actualBalance.trim() === "" || !Number.isFinite(actual) || actual < 0) {
      toast.error(t("Balance must be a non-negative number"));
      return null;
    }
    return actual;
  };

  const handleCompare = async () => {
    const actual = parseActualBalance();
    if (actual === null) return;
    setReconciling(true);
    try {
      const result = await reconcileChannelUpstreamBilling(
        channelId,
        actual,
        reconcileNote.trim(),
        true,
      );
      if (!result.success) {
        toast.error(result.message || t("Failed to load records"));
        return;
      }
      setPreview(result.data);
    } catch {
      toast.error(t("Failed to load records"));
    } finally {
      setReconciling(false);
    }
  };

  const handleConfirmReconcile = async () => {
    const actual = parseActualBalance();
    if (actual === null || !preview) return;
    if (preview.note_required && !reconcileNote.trim()) {
      toast.error(
        t(
          "Difference exceeds tolerance; a note is required (shortfall = loss, surplus = overflow).",
        ),
      );
      return;
    }
    setReconciling(true);
    try {
      const result = await reconcileChannelUpstreamBilling(
        channelId,
        actual,
        reconcileNote.trim(),
        false,
      );
      if (!result.success) {
        toast.error(result.message || t("Failed to save"));
        return;
      }
      toast.success(t("Reconciliation saved"));
      setActualBalance("");
      setReconcileNote("");
      setPreview(null);
      invalidateBalance();
    } catch {
      toast.error(t("Failed to save"));
    } finally {
      setReconciling(false);
    }
  };

  const phaseBadge = () => {
    if (!status) return null;
    if (status.phase === "trial") {
      return (
        <StatusBadge
          label={t("Testing")}
          variant="info"
          size="sm"
          copyable={false}
        />
      );
    }
    if (status.phase === "commercial") {
      return (
        <StatusBadge
          label={t("Commercial")}
          variant="success"
          size="sm"
          copyable={false}
        />
      );
    }
    return (
      <StatusBadge
        label={t("Disabled")}
        variant="neutral"
        size="sm"
        copyable={false}
      />
    );
  };

  let modeLabel = t("Disabled");
  if (status?.mode === "quota") modeLabel = t("Trial Quota (USD)");
  if (status?.mode === "time") modeLabel = t("Free Until Date");

  // 时间模式测试期内上游免费，没有可对账的余额口径。
  const reconcileBlocked =
    !status ||
    status.phase === "disabled" ||
    (status.mode === "time" && status.phase === "trial");

  const summaryRow = (label: string, value: string) => (
    <div className="flex items-center justify-between gap-2 py-1 text-sm">
      <span className="text-muted-foreground">{label}</span>
      <span className="font-mono text-xs tabular-nums">{value}</span>
    </div>
  );

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{t("Upstream Balance")}</DialogTitle>
            <DialogDescription>
              {channel ? `${channel.name || t("Channel")} #${channel.id}` : ""}
            </DialogDescription>
          </DialogHeader>

          {isLoading || !status ? (
            <p className="text-muted-foreground py-6 text-center text-sm">
              {t("Loading...")}
            </p>
          ) : (
            <div className="max-h-[65vh] space-y-4 overflow-y-auto pr-1">
              <div className="rounded-md border px-3 py-2">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted-foreground text-sm">
                    {t("Test Mode")}: {modeLabel}
                  </span>
                  {phaseBadge()}
                </div>
                <div className="divide-border divide-y">
                  {status.mode === "quota" &&
                    summaryRow(
                      t("Trial Quota (USD)"),
                      `${formatLogQuota(status.trial_cost_quota)} / ${formatLogQuota(status.trial_quota_quota)}`,
                    )}
                  {status.mode === "time" &&
                    summaryRow(
                      t("Commercial Conversion Time"),
                      formatTime(status.commercial_at),
                    )}
                  {status.converted_at > 0 &&
                    summaryRow(
                      t("Converted At"),
                      formatTime(status.converted_at),
                    )}
                  {summaryRow(
                    t("Trial Cost"),
                    formatLogQuota(status.trial_cost_quota),
                  )}
                  {summaryRow(
                    t("Paid Cost"),
                    formatLogQuota(status.paid_cost_quota),
                  )}
                  {summaryRow(
                    t("Recharge Total"),
                    formatLogQuota(status.recharge_total_quota),
                  )}
                  <div className="flex items-center justify-between gap-2 py-1.5 text-sm">
                    <span className="font-medium">{t("Expected Balance")}</span>
                    <span className="font-mono text-sm font-semibold tabular-nums">
                      {formatLogQuota(status.expected_balance_quota)}
                    </span>
                  </div>
                </div>
              </div>

              {!status.price_configured && (
                <Alert>
                  <AlertTriangle className="size-4" />
                  <AlertDescription className="flex items-center justify-between gap-2">
                    <span>
                      {t(
                        "No upstream prices configured; cost and balance cannot be estimated.",
                      )}
                    </span>
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => setPricesOpen(true)}
                    >
                      {t("Upstream Prices")}
                    </Button>
                  </AlertDescription>
                </Alert>
              )}

              {status.phase === "commercial" && (
                <div className="space-y-2 rounded-md border px-3 py-2">
                  <p className="text-sm font-medium">{t("Record Recharge")}</p>
                  <div className="flex gap-2">
                    <Input
                      className="h-8 font-mono text-xs tabular-nums"
                      type="number"
                      min="0"
                      step="0.01"
                      placeholder={t("Amount (USD)")}
                      value={rechargeAmount}
                      onChange={(e) => setRechargeAmount(e.target.value)}
                    />
                    <Input
                      className="h-8 text-xs"
                      placeholder={t("Note")}
                      value={rechargeNote}
                      onChange={(e) => setRechargeNote(e.target.value)}
                    />
                    <Button
                      size="sm"
                      onClick={handleRecharge}
                      disabled={recharging || !rechargeAmount.trim()}
                    >
                      {t("Save")}
                    </Button>
                  </div>
                </div>
              )}

              {!reconcileBlocked && (
                <div className="space-y-2 rounded-md border px-3 py-2">
                  <p className="text-sm font-medium">{t("Reconcile")}</p>
                  <p className="text-muted-foreground text-xs">
                    {t(
                      "Check the real balance on the upstream console, enter it here, then compare and confirm.",
                    )}
                  </p>
                  <Input
                    className="h-8 font-mono text-xs tabular-nums"
                    type="number"
                    min="0"
                    step="0.01"
                    placeholder={t("Actual Upstream Balance (USD)")}
                    value={actualBalance}
                    onChange={(e) => {
                      setActualBalance(e.target.value);
                      setPreview(null);
                    }}
                  />
                  {preview && (
                    <div className="bg-muted/40 rounded-md px-3 py-2">
                      {summaryRow(
                        t("Expected Balance"),
                        formatLogQuota(preview.expected_balance_quota),
                      )}
                      {summaryRow(
                        t("Actual Balance"),
                        formatLogQuota(preview.actual_balance_quota),
                      )}
                      {summaryRow(
                        t("Difference"),
                        `${preview.diff_quota >= 0 ? "+" : ""}${formatLogQuota(preview.diff_quota)}`,
                      )}
                      {summaryRow(
                        t("Tolerance"),
                        formatLogQuota(preview.tolerance_quota),
                      )}
                      <p
                        className={
                          preview.note_required
                            ? "pt-1 text-xs text-amber-600"
                            : "text-muted-foreground pt-1 text-xs"
                        }
                      >
                        {preview.note_required
                          ? t(
                              "Difference exceeds tolerance; a note is required (shortfall = loss, surplus = overflow).",
                            )
                          : t("Within tolerance; no note needed.")}
                      </p>
                    </div>
                  )}
                  <Textarea
                    className="min-h-16 text-xs"
                    placeholder={t("Note")}
                    value={reconcileNote}
                    onChange={(e) => setReconcileNote(e.target.value)}
                  />
                  <div className="flex justify-end gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={handleCompare}
                      disabled={reconciling || !actualBalance.trim()}
                    >
                      {t("Compare")}
                    </Button>
                    <Button
                      size="sm"
                      onClick={handleConfirmReconcile}
                      disabled={
                        reconciling ||
                        !preview ||
                        (preview.note_required && !reconcileNote.trim())
                      }
                    >
                      {t("Confirm Reconciliation")}
                    </Button>
                  </div>
                </div>
              )}

              <div className="space-y-1">
                <p className="text-sm font-medium">{t("Recharge History")}</p>
                {!recharges || recharges.length === 0 ? (
                  <p className="text-muted-foreground text-xs">
                    {t("No records yet")}
                  </p>
                ) : (
                  <div className="max-h-32 space-y-1 overflow-y-auto">
                    {recharges.map((item) => (
                      <div
                        key={item.id}
                        className="flex items-center justify-between gap-2 text-xs"
                      >
                        <span className="text-muted-foreground whitespace-nowrap">
                          {formatTime(item.created_at)}
                        </span>
                        <span className="flex-1 truncate">{item.note}</span>
                        <span className="font-mono font-medium tabular-nums">
                          {formatLogQuota(item.amount_quota)}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              <div className="space-y-1">
                <p className="text-sm font-medium">
                  {t("Reconciliation History")}
                </p>
                {!reconciliations || reconciliations.length === 0 ? (
                  <p className="text-muted-foreground text-xs">
                    {t("No records yet")}
                  </p>
                ) : (
                  <div className="max-h-40 space-y-1 overflow-y-auto">
                    {reconciliations.map((item) => (
                      <div
                        key={item.id}
                        className="flex items-center justify-between gap-2 text-xs"
                      >
                        <span className="text-muted-foreground whitespace-nowrap">
                          {formatTime(item.created_at)}
                        </span>
                        <span className="flex-1 truncate">{item.note}</span>
                        <span className="font-mono tabular-nums">
                          {formatLogQuota(item.actual_balance_quota)}
                        </span>
                        <span
                          className={`font-mono tabular-nums ${
                            item.diff_quota < 0
                              ? "text-rose-500"
                              : "text-emerald-600"
                          }`}
                        >
                          {item.diff_quota >= 0 ? "+" : ""}
                          {formatLogQuota(item.diff_quota)}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>
          )}
        </DialogContent>
      </Dialog>

      <ChannelPricesDialog
        channel={channel}
        open={pricesOpen}
        onOpenChange={(nextOpen) => {
          setPricesOpen(nextOpen);
          if (!nextOpen) {
            queryClient.invalidateQueries({
              queryKey: ["channel-upstream-billing", channelId],
            });
          }
        }}
      />
    </>
  );
}
