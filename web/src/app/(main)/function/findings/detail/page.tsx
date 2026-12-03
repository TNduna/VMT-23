"use client";

import * as React from "react";

import Link from "next/link";
import { useSearchParams } from "next/navigation";

import { ArrowLeftIcon, ArrowUpRightIcon, BotIcon, FileTextIcon, Loader2Icon, ShieldAlertIcon } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { CopyButton } from "@/components/copy-button";
import { FindingAutoChat } from "@/components/finding-auto-chat";
import { FindingReproductionPanel } from "@/components/finding-reproduction-panel";
import { FindingRetestPanel } from "@/components/finding-retest-panel";
import { FindingTrafficPanel } from "@/components/finding-traffic-panel";
import { Markdown } from "@/components/markdown";
import { StatusBadge } from "@/components/status-badge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { SidebarTrigger } from "@/components/ui/sidebar";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import { statusMeta } from "@/lib/status";
import type { Finding, FindingStatus, Severity } from "@/lib/types";

import { FindingLineageView } from "./lineage";

const SEVERITIES: Severity[] = ["critical", "high", "medium", "low"];
const FINDING_STATUSES: FindingStatus[] = [
  "pending",
  "in_progress",
  "confirmed",
  "resolved",
  "fixed",
  "false_positive",
  "ignored",
  "duplicate",
  "risk_accepted",
];

function fmtTime(ts: string) {
  return new Date(ts).toLocaleString("en-US");
}

function usesStructuredReproduction(report: string) {
  return (
    /^##\s+(?:\u590d\u73b0\u6b65\u9aa4|\u6d4b\u8bd5\u8fc7\u7a0b|\u590d\u73b0\u8fc7\u7a0b)\s*$/im.test(report) &&
    /^\s*(?:###\s*)?\u6b65\u9aa4\s*\d+[.\u3001:\uff1a)\uff09]/im.test(report)
  );
}

// FieldRow is one label/value line in the right-hand status panel.
function FieldRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-3 py-2.5">
      <span className="shrink-0 pt-0.5 text-muted-foreground text-xs">{label}</span>
      <div className="flex min-w-0 flex-col items-end gap-1 text-right text-sm">{children}</div>
    </div>
  );
}

function FindingDetailInner() {
  const { t } = useTranslation();
  const searchParams = useSearchParams();
  const id = searchParams.get("id") ?? "";
  const contextTaskId = searchParams.get("context_task") ?? "";
  const backHref = contextTaskId ? `/function/tasks/detail?id=${contextTaskId}&tab=findings` : "/function/findings";
  const [finding, setFinding] = React.useState<Finding | null>(null);
  const [loaded, setLoaded] = React.useState(false);
  const [tab, setTab] = React.useState("overview");
  const [reportGenerating, setReportGenerating] = React.useState(false);
  const [autoChatOpen, setAutoChatOpen] = React.useState(false);
  const [reportChatOpen, setReportChatOpen] = React.useState(false);
  const title = finding?.name || finding?.vulnclass || t("finding_detail.uncategorized");

  const load = React.useCallback(() => {
    if (!id) {
      setLoaded(true);
      return;
    }
    api
      .getFinding(id, contextTaskId || undefined)
      .then((f) => setFinding(f))
      .catch(() => setFinding(null))
      .finally(() => setLoaded(true));
  }, [contextTaskId, id]);
  React.useEffect(() => {
    load();
  }, [load]);

  const changeSeverity = React.useCallback(
    async (next: Severity) => {
      if (!finding || finding.inherited || next === finding.severity) return;
      const prev = finding.severity;
      setFinding({ ...finding, severity: next });
      try {
        const updated = await api.setFindingSeverity(id, next);
        setFinding(updated);
        toast.success(t("finding_detail.severity_updated", { label: statusMeta("severity", next).label }));
      } catch (e) {
        setFinding((cur) => (cur ? { ...cur, severity: prev } : cur));
        toast.error(t("finding_detail.update_failed", { error: (e as Error).message }));
      }
    },
    [finding, id, t],
  );

  const changeStatus = React.useCallback(
    async (next: FindingStatus) => {
      if (!finding || finding.inherited || next === finding.status) return;
      const prev = finding.status;
      setFinding({ ...finding, status: next });
      try {
        const updated = await api.setFindingStatus(id, next);
        setFinding(updated);
        toast.success(t("finding_detail.status_updated", { label: statusMeta("finding", next).label }));
      } catch (e) {
        setFinding((cur) => (cur ? { ...cur, status: prev } : cur));
        toast.error(t("finding_detail.update_failed", { error: (e as Error).message }));
      }
    },
    [finding, id, t],
  );

  const generateReport = React.useCallback(async () => {
    if (!finding || finding.inherited || reportGenerating) return;
    setReportGenerating(true);
    try {
      await api.generateFindingReport(id);
      toast.success(t("finding_detail.report_requested"));
      // The reporter runs asynchronously. Refresh once after it has had a
      // chance to persist the report, while keeping the button available if
      // the run is delayed or interrupted.
      window.setTimeout(() => void load(), 2000);
    } catch (e) {
      toast.error(t("finding_detail.report_request_failed", { error: (e as Error).message }));
    } finally {
      setReportGenerating(false);
    }
  }, [finding, id, load, reportGenerating, t]);

  if (!finding) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-3 p-10 text-center">
        <p className="text-muted-foreground">
          {loaded ? t("finding_detail.not_found", { id }) : t("finding_detail.loading")}
        </p>
        {loaded && (
          <Button asChild variant="outline">
            <Link href={backHref}>
              <ArrowLeftIcon /> {t("finding_detail.back_to_findings")}
            </Link>
          </Button>
        )}
      </div>
    );
  }

  const structuredReproduction = usesStructuredReproduction(finding.report || "");

  return (
    <>
      <Tabs value={tab} onValueChange={setTab} className="flex flex-1 flex-col gap-0">
        {/* Sticky header */}
        <header className="sticky top-0 z-10 flex flex-col gap-2 border-b bg-background/95 px-4 py-2.5 backdrop-blur lg:px-6">
          <div className="flex flex-wrap items-center gap-2">
            <SidebarTrigger className="-ml-1" />
            <Button asChild variant="ghost" size="icon" className="size-7">
              <Link href={backHref}>
                <ArrowLeftIcon />
              </Link>
            </Button>
            <ShieldAlertIcon className="size-4 text-muted-foreground" />
            {finding.case_id ? (
              <Button asChild variant="outline" size="sm">
                <Link
                  href={`/function/findings/case?id=${finding.case_id}${contextTaskId ? `&context_task=${contextTaskId}` : ""}`}
                >
                  {t("finding_detail.finding_folder")}
                </Link>
              </Button>
            ) : null}
            <h1 className="max-w-md truncate font-semibold text-sm" title={title}>
              {title}
            </h1>
            <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-muted-foreground text-xs">
              #{finding.id}
            </code>
            <Separator orientation="vertical" className="mx-1 h-4" />
            <StatusBadge domain="severity" value={finding.severity} dot />
            <StatusBadge domain="finding" value={finding.status} dot />
            <Button
              variant="outline"
              size="sm"
              onClick={() => setAutoChatOpen(true)}
              title={t("finding_detail.open_auto_chat")}
            >
              <BotIcon data-icon="inline-start" />
              {t("finding_detail.ask_auto")}
            </Button>
            {!finding.inherited ? (
              <Button
                variant="outline"
                size="sm"
                onClick={() => setReportChatOpen(true)}
                title={t("finding_detail.open_report_chat")}
              >
                <FileTextIcon data-icon="inline-start" />
                {t("finding_detail.adjust_report")}
              </Button>
            ) : null}
            {finding.inherited && finding.source_task_id && (
              <Badge variant="outline">
                {t("finding_detail.source_task_read_only", { id: finding.source_task_id })}
              </Badge>
            )}
          </div>
          <TabsList>
            <TabsTrigger value="overview">{t("finding_detail.overview")}</TabsTrigger>
            <TabsTrigger value="lineage">{t("finding_detail.lineage")}</TabsTrigger>
          </TabsList>
        </header>

        {/* Tab content */}
        <div className="flex-1 p-4 lg:p-6">
          {/* Overview: left (summary + evidence) / right (status panel) */}
          <TabsContent value="overview" className="mt-0">
            <div className="grid gap-4 lg:grid-cols-3">
              {/* Left column */}
              <div className="flex flex-col gap-4 lg:col-span-2">
                <Card>
                  <CardHeader>
                    <CardTitle className="text-sm">{t("finding_detail.summary")}</CardTitle>
                  </CardHeader>
                  <CardContent>
                    <p className="whitespace-pre-wrap text-sm leading-relaxed">
                      {finding.summary || t("finding_detail.no_summary")}
                    </p>
                  </CardContent>
                </Card>
                {structuredReproduction ? (
                  <FindingReproductionPanel finding={finding} contextTask={contextTaskId || undefined} />
                ) : (
                  <>
                    <Card>
                      <CardHeader>
                        <CardTitle className="text-sm">{t("finding_detail.evidence_poc")}</CardTitle>
                      </CardHeader>
                      <CardContent>
                        {finding.evidence ? (
                          <pre className="max-h-[46vh] overflow-auto whitespace-pre-wrap rounded-md bg-muted px-3 py-2 font-mono text-xs">
                            {finding.evidence}
                          </pre>
                        ) : (
                          <p className="text-muted-foreground text-sm">{t("finding_detail.no_evidence")}</p>
                        )}
                      </CardContent>
                    </Card>
                    <FindingTrafficPanel
                      key={`traffic:${id}`}
                      findingId={id}
                      contextTask={contextTaskId || undefined}
                      readOnly={finding.inherited}
                      onChanged={load}
                    />
                    <Card>
                      <CardHeader className="flex-row items-center justify-between">
                        <CardTitle className="text-sm">{t("finding_detail.detailed_report")}</CardTitle>
                        <div className="flex flex-wrap items-center justify-end gap-2">
                          {finding.report && (
                            <CopyButton text={finding.report} successMessage={t("finding_detail.report_copied")} />
                          )}
                          {!finding.inherited ? (
                            <Button
                              variant="outline"
                              size="sm"
                              onClick={() => void generateReport()}
                              disabled={reportGenerating}
                              title={t("finding_detail.report_agent_title")}
                            >
                              {reportGenerating ? (
                                <Loader2Icon data-icon="inline-start" className="animate-spin" />
                              ) : (
                                <FileTextIcon data-icon="inline-start" />
                              )}
                              {finding.report
                                ? t("finding_detail.regenerate_report")
                                : t("finding_detail.generate_report")}
                            </Button>
                          ) : null}
                        </div>
                      </CardHeader>
                      <CardContent>
                        {finding.report_stale ? (
                          <Alert>
                            <AlertDescription>{t("finding_detail.evidence_changed")}</AlertDescription>
                          </Alert>
                        ) : null}
                        {finding.report ? (
                          <Markdown text={finding.report} />
                        ) : (
                          <p className="text-muted-foreground text-sm">{t("finding_detail.no_report")}</p>
                        )}
                      </CardContent>
                    </Card>
                  </>
                )}
              </div>

              {/* Right column: status panel */}
              <div className="flex min-w-0 flex-col gap-4 lg:sticky lg:top-24 lg:self-start">
                <Card className="h-fit">
                  <CardHeader>
                    <CardTitle className="text-sm">{t("finding_detail.status")}</CardTitle>
                  </CardHeader>
                  <CardContent className="divide-y">
                    {/* Finding ID */}
                    <FieldRow label={t("finding_detail.finding_id")}>
                      <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-muted-foreground text-xs">
                        #{finding.id}
                      </code>
                    </FieldRow>

                    {/* Severity */}
                    <FieldRow label={t("finding_detail.severity")}>
                      {finding.inherited ? (
                        <StatusBadge domain="severity" value={finding.severity} dot />
                      ) : (
                        <Select value={finding.severity} onValueChange={(v) => changeSeverity(v as Severity)}>
                          <SelectTrigger
                            size="sm"
                            className="h-7 w-auto border-none px-1 shadow-none focus-visible:ring-0"
                          >
                            <StatusBadge domain="severity" value={finding.severity} dot />
                          </SelectTrigger>
                          <SelectContent position="popper" align="end">
                            <SelectGroup>
                              {SEVERITIES.map((sv) => (
                                <SelectItem key={sv} value={sv}>
                                  {statusMeta("severity", sv).label}
                                </SelectItem>
                              ))}
                            </SelectGroup>
                          </SelectContent>
                        </Select>
                      )}
                    </FieldRow>

                    {/* Status */}
                    <FieldRow label={t("finding_detail.finding_status")}>
                      {finding.inherited ? (
                        <StatusBadge domain="finding" value={finding.status} dot />
                      ) : (
                        <Select value={finding.status} onValueChange={(v) => changeStatus(v as FindingStatus)}>
                          <SelectTrigger
                            size="sm"
                            className="h-7 w-auto border-none px-1 shadow-none focus-visible:ring-0"
                          >
                            <StatusBadge domain="finding" value={finding.status} dot />
                          </SelectTrigger>
                          <SelectContent position="popper" align="end">
                            <SelectGroup>
                              {FINDING_STATUSES.map((st) => (
                                <SelectItem key={st} value={st}>
                                  {statusMeta("finding", st).label}
                                </SelectItem>
                              ))}
                            </SelectGroup>
                          </SelectContent>
                        </Select>
                      )}
                    </FieldRow>

                    {/* Vulnerability type */}
                    <FieldRow label={t("finding_detail.finding_type")}>
                      {finding.vulnclass ? (
                        <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">{finding.vulnclass}</code>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </FieldRow>

                    {/* Affected assets */}
                    <FieldRow label={t("finding_detail.affected_assets")}>
                      {finding.assets && finding.assets.length > 0 ? (
                        <div className="flex flex-wrap justify-end gap-1">
                          {finding.assets.map((a) => (
                            <code
                              key={a.id}
                              className="max-w-[16rem] truncate rounded bg-muted px-1.5 py-0.5 font-mono text-xs"
                              title={`${a.type} · ${a.label}`}
                            >
                              {a.label}
                            </code>
                          ))}
                        </div>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </FieldRow>

                    {/* Parent task */}
                    <FieldRow label={t("finding_detail.task")}>
                      {finding.task_id ? (
                        <Link
                          href={`/function/tasks/detail?id=${finding.task_id}`}
                          className="inline-flex max-w-[16rem] items-center gap-1 text-primary hover:underline"
                          title={finding.task_description}
                        >
                          <span className="truncate">{finding.task_description || `#${finding.task_id}`}</span>
                          <ArrowUpRightIcon className="size-3 shrink-0" />
                        </Link>
                      ) : (
                        <span className="text-muted-foreground">{t("finding_detail.task_deleted")}</span>
                      )}
                    </FieldRow>

                    {/* Discovered at */}
                    <FieldRow label={t("finding_detail.discovered_at")}>
                      <span className="tabular-nums">{fmtTime(finding.ts)}</span>
                    </FieldRow>
                  </CardContent>
                </Card>
                <FindingRetestPanel
                  key={`retest:${id}`}
                  findingId={id}
                  readOnly={finding.inherited}
                  onCompleted={load}
                />
              </div>
            </div>
          </TabsContent>

          {/* Lineage graph: attack path traced from the task's initial node to this finding node */}
          <TabsContent value="lineage" className="mt-0">
            <FindingLineageView findingId={finding.id} />
          </TabsContent>
        </div>
      </Tabs>
      <FindingAutoChat findingId={finding.id} findingTitle={title} open={autoChatOpen} onOpenChange={setAutoChatOpen} />
      <FindingAutoChat
        findingId={finding.id}
        findingTitle={title}
        agentKey="reporter"
        agentLabel={t("finding_detail.report_agent")}
        promptPlaceholder={t("finding_detail.report_prompt")}
        modal
        initialConversationId={finding.report_conversation_id}
        open={reportChatOpen}
        onOpenChange={setReportChatOpen}
      />
    </>
  );
}

// useSearchParams must sit under a Suspense boundary for static export.
export default function FindingDetailPage() {
  return (
    <React.Suspense fallback={null}>
      <FindingDetailInner />
    </React.Suspense>
  );
}
