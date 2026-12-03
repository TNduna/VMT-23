// Channel field table and config value parsing tools.
//
// Split from the page because this is **data**, not a view: it describes which
// fields each channel has, which control each uses, and the two-way conversion
// from form text to config value (JSON). With this in its own file, adding a
// channel only requires editing here; the page itself doesn't need to change.
// Channel type display names and intros. Placed in the frontend because they only
// affect copy, and the backend doesn't need to know.
export const KIND_LABEL: Record<string, string> = {
  dingtalk: "DingTalk",
  feishu: "Feishu",
  wecom: "WeCom",
  webhook: "Generic Webhook",
  telegram: "Telegram",
  email: "Email",
};

// Per-channel configuration field definitions.
//
// Intentionally kept as a frontend field table instead of having the backend emit
// a schema: the backend only handles Validate (required/format), while the UI needs
// layout and control types — two different concerns. The only coupling point is
// secret_keys: the backend tells us which fields should render as password inputs,
// because only each channel implementation knows which values are credentials
// (WeCom's entire Webhook URL is a credential, whereas DingTalk only treats secret
// as one). Missing an entry for a new channel merely renders a blank form instead
// of failing silently (the UI shows a hint when fields are empty).
export type FieldKind = "text" | "password" | "number" | "select" | "textarea" | "switch" | "kv" | "list";
export interface FieldDef {
  key: string;
  label: string;
  kind: FieldKind;
  placeholder?: string;
  help?: string;
  options?: { value: string; label: string }[];
}
export const CHANNEL_FIELDS: Record<string, FieldDef[]> = {
  dingtalk: [
    {
      key: "webhook",
      label: "Webhook address",
      kind: "text",
      placeholder: "https://oapi.dingtalk.com/robot/send?access_token=...",
    },
    {
      key: "secret",
      label: "Signing secret",
      kind: "password",
      help: "Fill in when robot security settings choose \"Signing\"; leave blank for \"Custom keyword\" or when security settings are not enabled",
    },
  ],
  feishu: [
    {
      key: "webhook",
      label: "Webhook address",
      kind: "text",
      placeholder: "https://open.feishu.cn/open-apis/bot/v2/hook/...",
    },
    { key: "secret", label: "Signature verification key", kind: "password", help: "Fill in when robot enables \"Signature verification\"; otherwise leave blank" },
  ],
  wecom: [
    {
      key: "webhook",
      label: "Webhook address",
      kind: "text",
      placeholder: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...",
    },
  ],
  webhook: [
    { key: "url", label: "Target URL", kind: "text", placeholder: "https://your-endpoint.example.com/hook" },
    {
      key: "method",
      label: "Request method",
      kind: "select",
      options: [
        { value: "POST", label: "POST (with body)" },
        { value: "PUT", label: "PUT (with body)" },
        { value: "PATCH", label: "PATCH (with body)" },
        { value: "GET", label: "GET (without body)" },
      ],
    },
    { key: "headers", label: "Custom request headers", kind: "kv", help: "One KEY=VALUE per line, e.g. Authorization=Bearer xxx" },
    {
      key: "body_template",
      label: "Request body template",
      kind: "textarea",
      help:
        "Leave blank for built-in default template. Variables: {{.Title}} {{.Batch}} {{.Count}} {{.HomeURL}} {{.SentAt}}, " +
        "and .Name/.VulnClass/.Severity/.Summary/.Assets/.DetailURL/.StatusLabel under range .Items. " +
        "For string insertion use {{json .Xxx}} instead of {{.Xxx}}, otherwise quotes in the title break JSON.",
    },
  ],
  telegram: [
    { key: "bot_token", label: "Bot Token", kind: "password", placeholder: "123456:ABC-DEF..." },
    { key: "chat_id", label: "Chat ID", kind: "text", placeholder: "-1001234567890" },
    {
      key: "base_url",
      label: "API address",
      kind: "text",
      placeholder: "https://api.telegram.org",
      help: "Leave blank for official address; fill in when using a self-built Bot API reverse proxy",
    },
  ],
  email: [
    { key: "host", label: "SMTP server", kind: "text", placeholder: "smtp.example.com" },
    {
      key: "port",
      label: "Port",
      kind: "number",
      placeholder: "587",
      help: "587 uses STARTTLS; for 465 enable \"Implicit TLS\"",
    },
    { key: "username", label: "Account", kind: "text" },
    { key: "password", label: "Password / Auth code", kind: "password" },
    { key: "from", label: "Sender", kind: "text", placeholder: "VMT-23@example.com" },
    { key: "to", label: "Recipient", kind: "list", help: "Separate multiple addresses with commas" },
    { key: "tls", label: "Implicit TLS", kind: "switch", help: "Open for port 465; keep off for 587 (auto STARTTLS)" },
  ],
};

export const SEVERITY_OPTIONS = [
  { value: "", label: "None" },
  { value: "low", label: "Low and above" },
  { value: "medium", label: "Medium and above" },
  { value: "high", label: "High and above" },
  { value: "critical", label: "Critical only" },
];

export type ChannelForm = {
  name: string;
  kind: string;
  mode: "realtime" | "digest";
  enabled: boolean;
  ratePerMin: string;
  config: Record<string, unknown>;
  minSeverity: string;
  includeText: string;
  excludeText: string;
  taskIDsText: string;
  assetIDsText: string;
  onStatusChange: boolean;
};

export const emptyForm = (kind: string): ChannelForm => ({
  name: "",
  kind,
  mode: "realtime",
  enabled: true,
  ratePerMin: "",
  config: {},
  minSeverity: "",
  includeText: "",
  excludeText: "",
  taskIDsText: "",
  assetIDsText: "",
  onStatusChange: false,
});

// parseKV parses a textarea with one KEY=VALUE entry per line.
export function parseKV(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const t = line.trim();
    if (!t) continue;
    const i = t.indexOf("=");
    if (i > 0) out[t.slice(0, i).trim()] = t.slice(i + 1).trim();
  }
  return out;
}
// parseIDs parses a comma- or whitespace-separated list of numeric IDs.
export function parseIDs(text: string): number[] {
  return text
    .split(/[\s,\uff0c]+/)
    .map((s) => s.trim())
    .filter(Boolean)
    .map((s) => Number(s))
    .filter((n) => Number.isFinite(n) && n > 0);
}
// parseKeywords parses a newline- or comma-separated list of keywords (vulnerability types may contain spaces).
export function parseKeywords(text: string): string[] {
  return text
    .split(/[\n,\uff0c]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}
