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
import { z } from "zod";

import {
  CHANNEL_STATUS,
  CHANNEL_TYPE_NEW_API,
  CHANNEL_TYPE_OLLAMA,
  CHANNEL_TYPE_SGLANG,
  CHANNEL_TYPE_TASK_PLUGIN,
  CHANNEL_TYPE_VLLM,
  CHANNEL_TYPE_VOLCENGINE_IMAGE,
  CLAUDE_FIELD_PASSTHROUGH_TYPES,
  ERROR_MESSAGES,
  FIELD_PASSTHROUGH_TYPES,
  MODEL_FETCHABLE_TYPES,
  OPENAI_FIELD_PASSTHROUGH_TYPES,
} from "../constants";
import type { Channel } from "../types";
import {
  CHANNEL_TYPE_ADVANCED_CUSTOM,
  advancedCustomConfigUsesRelativeUpstreamPath,
  hasValidAdvancedCustomModelListRoute,
  parseAdvancedCustomConfig,
  stringifyAdvancedCustomConfig,
  validateAdvancedCustomConfig,
} from "./advanced-custom";
import { readTaskExtendPluginKeys } from "./channel-plugin-extensions";
import { supportsResponsesWebSocket } from "./responses-websocket";

// ============================================================================
// Form Validation Schema
// ============================================================================

const SUPPORTED_PROXY_PROTOCOLS = new Set([
  "http:",
  "https:",
  "socks5:",
  "socks5h:",
]);

function isOptionalProxyURL(value: string | undefined): boolean {
  const trimmedValue = value?.trim() || "";
  if (!trimmedValue) return true;

  const schemeSeparatorIndex = trimmedValue.indexOf("://");
  if (schemeSeparatorIndex <= 0) return false;

  const authorityAndSuffix = trimmedValue.slice(schemeSeparatorIndex + 3);
  const suffixIndex = authorityAndSuffix.search(/[/?#]/);
  if (suffixIndex >= 0 && authorityAndSuffix.slice(suffixIndex) !== "/") {
    return false;
  }

  try {
    const parsedURL = new URL(trimmedValue);
    return (
      SUPPORTED_PROXY_PROTOCOLS.has(parsedURL.protocol) &&
      Boolean(parsedURL.hostname) &&
      parsedURL.port !== "0"
    );
  } catch {
    return false;
  }
}

export const HTTP_PROTOCOL_AUTO = "auto";
export const HTTP_PROTOCOL_HTTP1 = "http1";
export const MAX_HTTP2_CONNECTION_SHARDS = 8;

export function normalizeHttpProtocol(
  value: string | undefined | null,
): "auto" | "http1" {
  const normalized = String(value || "")
    .trim()
    .toLowerCase();
  if (normalized === HTTP_PROTOCOL_HTTP1) {
    return HTTP_PROTOCOL_HTTP1;
  }
  return HTTP_PROTOCOL_AUTO;
}

export function normalizeHttp2ConnectionShards(
  value: number | undefined | null,
): number {
  if (value == null || Number.isNaN(value) || value === 0) {
    return 1;
  }
  if (value < 1) {
    return 1;
  }
  if (value > MAX_HTTP2_CONNECTION_SHARDS) {
    return MAX_HTTP2_CONNECTION_SHARDS;
  }
  return value;
}

function parseOptionalJson(value: string | undefined): unknown {
  if (!value?.trim()) return undefined;
  return JSON.parse(value);
}

function isJsonObjectValue(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isOptionalJsonObject(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value);
    return parsed === undefined || isJsonObjectValue(parsed);
  } catch {
    return false;
  }
}

function isOptionalModelMapping(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value);
    if (parsed === undefined) return true;
    if (!isJsonObjectValue(parsed)) return false;
    return Object.values(parsed).every((item) => typeof item === "string");
  } catch {
    return false;
  }
}

function isOptionalStatusCodeMapping(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value);
    if (parsed === undefined) return true;
    if (!isJsonObjectValue(parsed)) return false;
    return Object.entries(parsed).every(([from, to]) => {
      const fromCode = Number(from);
      const toCode = Number(to);
      return (
        Number.isInteger(fromCode) &&
        Number.isInteger(toCode) &&
        fromCode >= 100 &&
        fromCode <= 599 &&
        toCode >= 100 &&
        toCode <= 599
      );
    });
  } catch {
    return false;
  }
}

function isCodexCredential(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value);
    if (parsed === undefined) return true;
    return (
      isJsonObjectValue(parsed) &&
      typeof parsed.access_token === "string" &&
      parsed.access_token.trim().length > 0 &&
      typeof parsed.account_id === "string" &&
      parsed.account_id.trim().length > 0
    );
  } catch {
    return false;
  }
}

function isVertexJsonKey(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value);
    if (parsed === undefined) return true;
    if (Array.isArray(parsed)) {
      return parsed.every((item) => isJsonObjectValue(item));
    }
    return isJsonObjectValue(parsed);
  } catch {
    return false;
  }
}

function addRequiredIssue(
  ctx: z.RefinementCtx,
  path: string,
  message: string,
): void {
  ctx.addIssue({
    code: z.ZodIssueCode.custom,
    path: [path],
    message,
  });
}

export const channelFormSchema = z
  .object({
    name: z.string().min(1, ERROR_MESSAGES.REQUIRED_NAME),
    type: z.number().min(0, ERROR_MESSAGES.REQUIRED_TYPE),
    base_url: z.string().optional(),
    task_plugin_key: z.string().optional(),
    task_extend_plugin_keys: z.array(z.string()).optional(),
    request_plugins: z.array(z.string()).optional(),
    key: z.string(),
    openai_organization: z.string().optional(),
    models: z.string().min(1, ERROR_MESSAGES.REQUIRED_MODELS),
    group: z.array(z.string()).min(1, ERROR_MESSAGES.REQUIRED_GROUP),
    model_mapping: z
      .string()
      .optional()
      .refine(
        isOptionalModelMapping,
        "Model mapping must be a JSON object with string values",
      ),
    priority: z.number().optional(),
    weight: z.number().optional(),
    test_model: z.string().optional(),
    auto_ban: z.number().optional(),
    status: z.number(),
    status_code_mapping: z
      .string()
      .optional()
      .refine(
        isOptionalStatusCodeMapping,
        "Status code mapping must use valid HTTP status codes",
      ),
    tag: z.string().optional(),
    remark: z
      .string()
      .max(5000, "Remark must be less than 5000 characters")
      .optional(),
    info: z
      .string()
      .max(255, "Channel Info must be less than 255 characters")
      .optional(),
    setting: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    param_override: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    header_override: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    settings: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    advanced_custom: z.string().optional(),
    other: z.string().optional(),
    // Multi-key options (not sent to backend directly)
    multi_key_mode: z.enum(["single", "batch", "multi_to_single"]).optional(),
    multi_key_type: z.enum(["random", "polling"]).optional(),
    batch_add_set_key_prefix_2_name: z.boolean().optional(),
    key_mode: z.enum(["append", "replace"]).optional(), // For editing multi-key channels
    // Channel extra settings (stored in setting JSON, not sent directly)
    force_format: z.boolean().optional(),
    thinking_to_content: z.boolean().optional(),
    proxy: z
      .string()
      .optional()
      .refine(isOptionalProxyURL, ERROR_MESSAGES.INVALID_PROXY),
    http_protocol: z.enum(["auto", "http1"]).optional(),
    http2_connection_shards: z.number().int().optional(),
    tls_insecure_skip_verify: z.boolean().optional(),
    no_charge_empty_failure: z.boolean().optional(),
    pass_through_body_enabled: z.boolean().optional(),
    responses_websocket_enabled: z.boolean().optional(),
    system_prompt: z.string().optional(),
    system_prompt_override: z.boolean().optional(),
    resolution_blacklist: z.record(z.string(), z.array(z.string())).optional(),
    model_route_configs: z
      .record(
        z.string(),
        z.object({
          priority: z
            .number()
            .int("Priority must be an integer")
            .min(1, "Priority must be at least 1")
            .max(100, "Priority must be no more than 100")
            .optional(),
          supports_4k: z.boolean(),
        }),
      )
      .optional(),
    // Type-specific settings (stored in settings JSON)
    is_enterprise_account: z.boolean().optional(), // OpenRouter specific
    vertex_key_type: z.enum(["json", "api_key"]).optional(), // Vertex AI specific
    vertex_project_id: z.string().optional(), // Vertex AI specific (api_key mode only)
    vertex_api_version: z.enum(["v1", "v1beta1"]).optional(), // Vertex AI Google model (Gemini, Imagen) path version
    aws_key_type: z.enum(["ak_sk", "api_key"]).optional(), // AWS specific
    aws_api_type: z.enum(["invoke_model", "mantle"]).optional(),
    azure_responses_version: z.string().optional(), // Azure specific
    // Field passthrough controls (stored in settings JSON)
    allow_service_tier: z.boolean().optional(), // OpenAI/Anthropic
    disable_store: z.boolean().optional(), // OpenAI only
    allow_safety_identifier: z.boolean().optional(), // OpenAI only
    allow_include_obfuscation: z.boolean().optional(), // OpenAI: include usage obfuscation
    allow_inference_geo: z.boolean().optional(), // OpenAI/Anthropic: inference geography
    allow_speed: z.boolean().optional(), // Anthropic: speed mode control
    claude_beta_query: z.boolean().optional(), // Anthropic: beta query passthrough
    ollama_openai_chat: z.boolean().optional(), // Ollama: OpenAI-compatible /v1/chat/completions instead of native /api/chat
    disable_task_polling_sleep: z.boolean().optional(),
    // Upstream model update settings (stored in settings JSON)
    upstream_model_update_check_enabled: z.boolean().optional(),
    upstream_model_update_auto_sync_enabled: z.boolean().optional(),
    upstream_model_update_ignored_models: z.string().optional(),
    // Upstream test period (stored in settings JSON as upstream_test)
    upstream_test_mode: z.enum(["", "quota", "time"]).optional(),
    upstream_test_trial_quota_usd: z.number().optional(),
    upstream_test_commercial_at: z.number().optional(),
    // Asset library settings (Volcengine Ark Native type 59 / Baidu DataBuilder type 61; stored in settings JSON)
    asset_upload_protocol: z
      .enum([
        "",
        "relay",
        "ark_official",
        "ecloud",
        "bit_official",
        "xswj_official",
        "byteplus_official",
        "baidu_databuilder",
        "qihoo360",
      ])
      .optional(),
    asset_upload_path: z.string().optional(),
    asset_query_path: z.string().optional(),
    asset_ak: z.string().optional(),
    asset_sk: z.string().optional(),
    asset_group_id: z.string().optional(),
    asset_project_name: z.string().optional(),
    asset_region: z.string().optional(),
    asset_endpoint: z.string().optional(),
    asset_auth_mode: z.enum(["", "v4", "bearer"]).optional(),
    // The bound plugin's channel settings (task plugin type, stored in settings JSON)
    plugin_config: z.record(z.string(), z.unknown()).optional(),
    // Switches of the bound plugin's relay routes that differ from their
    // defaults (task plugin type, stored in settings JSON)
    plugin_routes: z.record(z.string(), z.boolean()).optional(),
    // Their values as typed, null until edited (not sent to backend)
    plugin_config_draft: z
      .record(z.string(), z.unknown())
      .nullable()
      .optional(),
  })
  .superRefine((data, ctx) => {
    if (
      [
        3,
        8,
        36,
        45,
        CHANNEL_TYPE_VOLCENGINE_IMAGE,
        CHANNEL_TYPE_NEW_API,
        CHANNEL_TYPE_TASK_PLUGIN,
        CHANNEL_TYPE_VLLM,
        CHANNEL_TYPE_SGLANG,
      ].includes(data.type) &&
      !data.base_url?.trim()
    ) {
      addRequiredIssue(
        ctx,
        "base_url",
        "Base URL is required for this channel type",
      );
    }

    if (
      data.type === CHANNEL_TYPE_TASK_PLUGIN &&
      !data.task_plugin_key?.trim()
    ) {
      addRequiredIssue(ctx, "task_plugin_key", "Task plugin is required");
    }

    if (data.type === CHANNEL_TYPE_ADVANCED_CUSTOM) {
      const advancedCustomConfig = parseAdvancedCustomConfig(
        data.advanced_custom,
      );
      const advancedCustomError =
        validateAdvancedCustomConfig(advancedCustomConfig);
      if (advancedCustomError) {
        addRequiredIssue(ctx, "advanced_custom", advancedCustomError.message);
      }
      if (
        advancedCustomConfigUsesRelativeUpstreamPath(advancedCustomConfig) &&
        !data.base_url?.trim()
      ) {
        addRequiredIssue(
          ctx,
          "base_url",
          "Base URL is required when an advanced route uses an upstream path",
        );
      }
      if (
        data.upstream_model_update_check_enabled === true &&
        !hasValidAdvancedCustomModelListRoute(advancedCustomConfig)
      ) {
        addRequiredIssue(
          ctx,
          "upstream_model_update_check_enabled",
          "OpenAI Models route is required to enable upstream model checks",
        );
      }
    }

    if ([3, 18, 21, 39, 41, 49].includes(data.type) && !data.other?.trim()) {
      addRequiredIssue(
        ctx,
        "other",
        "This channel type requires additional configuration",
      );
    }

    if (data.type === 57) {
      if (data.multi_key_mode && data.multi_key_mode !== "single") {
        addRequiredIssue(
          ctx,
          "multi_key_mode",
          "Codex channels do not support batch creation",
        );
      }
      if (data.key?.trim() && !isCodexCredential(data.key)) {
        addRequiredIssue(
          ctx,
          "key",
          "Codex credential must be a JSON object with access_token and account_id",
        );
      }
    }

    if (
      data.type === 41 &&
      data.vertex_key_type === "json" &&
      data.key?.trim() &&
      !isVertexJsonKey(data.key)
    ) {
      addRequiredIssue(
        ctx,
        "key",
        "Vertex AI service account key must be valid JSON",
      );
    }

    if (
      data.type === 41 &&
      data.vertex_key_type === "api_key" &&
      data.multi_key_mode &&
      data.multi_key_mode !== "single"
    ) {
      addRequiredIssue(
        ctx,
        "multi_key_mode",
        "Vertex AI API Key mode does not support batch creation",
      );
    }

    if (data.upstream_test_mode === "quota") {
      const usd = data.upstream_test_trial_quota_usd;
      if (usd === undefined || !Number.isFinite(usd) || usd < 0 || usd > 1e9) {
        addRequiredIssue(
          ctx,
          "upstream_test_trial_quota_usd",
          "Trial quota must be a number between 0 and 1,000,000,000 USD",
        );
      }
    }
    if (
      data.upstream_test_mode === "time" &&
      !(
        data.upstream_test_commercial_at && data.upstream_test_commercial_at > 0
      )
    ) {
      addRequiredIssue(
        ctx,
        "upstream_test_commercial_at",
        "Commercial conversion time is required in time mode",
      );
    }

    const protocol = normalizeHttpProtocol(data.http_protocol);
    const shards = data.http2_connection_shards ?? 1;
    if (shards < 1 || shards > MAX_HTTP2_CONNECTION_SHARDS) {
      addRequiredIssue(
        ctx,
        "http2_connection_shards",
        ERROR_MESSAGES.INVALID_HTTP2_CONNECTION_SHARDS,
      );
    }
    if (protocol === HTTP_PROTOCOL_HTTP1 && shards > 1) {
      addRequiredIssue(
        ctx,
        "http2_connection_shards",
        ERROR_MESSAGES.INVALID_HTTP1_WITH_SHARDS,
      );
    }
  });

export type ChannelFormValues = z.infer<typeof channelFormSchema>;

// ============================================================================
// Default Form Values
// ============================================================================

export const CHANNEL_FORM_DEFAULT_VALUES: ChannelFormValues = {
  name: "",
  type: 1,
  base_url: "",
  task_plugin_key: "",
  task_extend_plugin_keys: [],
  request_plugins: [],
  key: "",
  openai_organization: "",
  models: "",
  group: ["default"],
  model_mapping: "",
  priority: 0,
  weight: 0,
  test_model: "",
  auto_ban: 1,
  status: CHANNEL_STATUS.ENABLED,
  status_code_mapping: "",
  tag: "",
  remark: "",
  info: "",
  setting: "",
  param_override: "",
  header_override: "",
  settings: "{}",
  other: "",
  multi_key_mode: "single",
  multi_key_type: "random",
  batch_add_set_key_prefix_2_name: false,
  key_mode: "append",
  // Channel extra settings
  force_format: false,
  thinking_to_content: false,
  proxy: "",
  http_protocol: HTTP_PROTOCOL_AUTO,
  http2_connection_shards: 1,
  tls_insecure_skip_verify: false,
  no_charge_empty_failure: false,
  pass_through_body_enabled: false,
  responses_websocket_enabled: false,
  system_prompt: "",
  system_prompt_override: false,
  resolution_blacklist: {},
  model_route_configs: {},
  // Type-specific settings
  is_enterprise_account: false,
  vertex_key_type: "json",
  vertex_project_id: "",
  vertex_api_version: "v1",
  aws_key_type: "ak_sk",
  aws_api_type: "invoke_model",
  azure_responses_version: "",
  // Field passthrough controls
  allow_service_tier: false,
  disable_store: false,
  allow_safety_identifier: false,
  allow_include_obfuscation: false,
  allow_inference_geo: false,
  allow_speed: false,
  claude_beta_query: false,
  ollama_openai_chat: false,
  disable_task_polling_sleep: false,
  upstream_model_update_check_enabled: false,
  upstream_model_update_auto_sync_enabled: false,
  upstream_model_update_ignored_models: "",
  upstream_test_mode: "",
  upstream_test_trial_quota_usd: 0,
  upstream_test_commercial_at: 0,
  advanced_custom: "",
  // Asset library settings
  asset_upload_protocol: "",
  asset_upload_path: "",
  asset_query_path: "",
  asset_ak: "",
  asset_sk: "",
  asset_group_id: "",
  asset_project_name: "",
  asset_region: "",
  asset_endpoint: "",
  asset_auth_mode: "",
  plugin_config: {},
  plugin_routes: {},
  plugin_config_draft: null,
};

// ============================================================================
// Transform Functions
// ============================================================================

/**
 * Transform Channel from API to Form default values
 */
export function transformChannelToFormDefaults(
  channel: Channel,
): ChannelFormValues {
  // Parse channel extra settings from setting field
  let extraSettings = {
    task_plugin_key: "",
    task_extend_plugin_keys: [] as string[],
    request_plugins: [] as string[],
    force_format: false,
    thinking_to_content: false,
    proxy: "",
    http_protocol: HTTP_PROTOCOL_AUTO as "auto" | "http1",
    http2_connection_shards: 1,
    tls_insecure_skip_verify: false,
    no_charge_empty_failure: false,
    pass_through_body_enabled: false,
    responses_websocket_enabled: false,
    system_prompt: "",
    system_prompt_override: false,
    resolution_blacklist: {} as Record<string, string[]>,
    model_route_configs: {} as ChannelFormValues["model_route_configs"],
  };

  if (channel.setting) {
    try {
      const parsed = JSON.parse(channel.setting);
      const protocol = normalizeHttpProtocol(parsed.http_protocol);
      const shards = normalizeHttp2ConnectionShards(
        parsed.http2_connection_shards,
      );
      extraSettings = {
        task_plugin_key: parsed.task_plugin_key || "",
        task_extend_plugin_keys: readTaskExtendPluginKeys(channel.type, parsed),
        request_plugins: Array.isArray(parsed.request_plugins)
          ? parsed.request_plugins.filter(
              (id: unknown): id is string => typeof id === "string",
            )
          : [],
        force_format: parsed.force_format || false,
        thinking_to_content: parsed.thinking_to_content || false,
        proxy: parsed.proxy || "",
        http_protocol: protocol,
        http2_connection_shards: protocol === HTTP_PROTOCOL_HTTP1 ? 1 : shards,
        tls_insecure_skip_verify: parsed.tls_insecure_skip_verify === true,
        no_charge_empty_failure: parsed.no_charge_empty_failure === true,
        pass_through_body_enabled: parsed.pass_through_body_enabled || false,
        responses_websocket_enabled:
          parsed.responses_websocket_enabled === true,
        system_prompt: parsed.system_prompt || "",
        system_prompt_override: parsed.system_prompt_override || false,
        resolution_blacklist: parsed.resolution_blacklist || {},
        model_route_configs: parsed.model_route_configs || {},
      };
    } catch (error) {
      // eslint-disable-next-line no-console
      console.error("Failed to parse channel setting:", error);
    }
  }

  // Parse type-specific settings from settings field
  let vertexKeyType: "json" | "api_key" = "json";
  let vertexProjectId = "";
  let vertexApiVersion: "v1" | "v1beta1" = "v1";
  let azureResponsesVersion = "";
  let isEnterpriseAccount = false;
  let awsKeyType: "ak_sk" | "api_key" = "ak_sk";
  let awsApiType: "invoke_model" | "mantle" = "invoke_model";
  let allowServiceTier = false;
  let disableStore = false;
  let allowSafetyIdentifier = false;
  let allowIncludeObfuscation = false;
  let allowInferenceGeo = false;
  let allowSpeed = false;
  let claudeBetaQuery = false;
  let ollamaOpenAIChat = false;
  let disableTaskPollingSleep = false;
  let upstreamModelUpdateCheckEnabled = false;
  let upstreamModelUpdateAutoSyncEnabled = false;
  let upstreamModelUpdateIgnoredModels = "";
  let upstreamTestMode: "" | "quota" | "time" = "";
  let upstreamTestTrialQuotaUsd = 0;
  let upstreamTestCommercialAt = 0;
  let advancedCustom = "";
  let pluginConfig: Record<string, unknown> = {};
  let pluginRoutes: Record<string, boolean> = {};
  let assetUploadProtocol:
    | ""
    | "relay"
    | "ark_official"
    | "ecloud"
    | "bit_official"
    | "xswj_official"
    | "byteplus_official"
    | "baidu_databuilder"
    | "qihoo360" = "";
  let assetUploadPath = "";
  let assetQueryPath = "";
  let assetAk = "";
  let assetSk = "";
  let assetGroupId = "";
  let assetProjectName = "";
  let assetRegion = "";
  let assetEndpoint = "";
  let assetAuthMode: "" | "v4" | "bearer" = "";

  if (channel.settings) {
    try {
      const parsed = JSON.parse(channel.settings);
      vertexKeyType = parsed.vertex_key_type || "json";
      vertexProjectId = parsed.vertex_project_id || "";
      vertexApiVersion =
        parsed.vertex_api_version === "v1beta1" ? "v1beta1" : "v1";
      azureResponsesVersion = parsed.azure_responses_version || "";
      isEnterpriseAccount = parsed.openrouter_enterprise === true;
      awsKeyType = parsed.aws_key_type || "ak_sk";
      awsApiType = parsed.aws_api_type || "invoke_model";
      allowServiceTier = parsed.allow_service_tier === true;
      disableStore = parsed.disable_store === true;
      allowSafetyIdentifier = parsed.allow_safety_identifier === true;
      allowIncludeObfuscation = parsed.allow_include_obfuscation === true;
      allowInferenceGeo = parsed.allow_inference_geo === true;
      allowSpeed = parsed.allow_speed === true;
      claudeBetaQuery = parsed.claude_beta_query === true;
      ollamaOpenAIChat = parsed.ollama_openai_chat === true;
      disableTaskPollingSleep = parsed.disable_task_polling_sleep === true;
      upstreamModelUpdateCheckEnabled =
        parsed.upstream_model_update_check_enabled === true;
      upstreamModelUpdateAutoSyncEnabled =
        parsed.upstream_model_update_auto_sync_enabled === true;
      upstreamModelUpdateIgnoredModels = Array.isArray(
        parsed.upstream_model_update_ignored_models,
      )
        ? parsed.upstream_model_update_ignored_models.join(",")
        : "";
      if (
        parsed.upstream_test?.mode === "quota" ||
        parsed.upstream_test?.mode === "time"
      ) {
        upstreamTestMode = parsed.upstream_test.mode;
        upstreamTestTrialQuotaUsd = Number(
          parsed.upstream_test.trial_quota_usd || 0,
        );
        upstreamTestCommercialAt = Number(
          parsed.upstream_test.commercial_at || 0,
        );
      }
      if (parsed.advanced_custom) {
        advancedCustom = stringifyAdvancedCustomConfig(parsed.advanced_custom);
      }
      if (isJsonObjectValue(parsed.plugin_config)) {
        pluginConfig = parsed.plugin_config;
      }
      if (isJsonObjectValue(parsed.plugin_routes)) {
        pluginRoutes = Object.fromEntries(
          Object.entries(parsed.plugin_routes).filter(
            (entry): entry is [string, boolean] => typeof entry[1] === "boolean",
          ),
        );
      }
      assetUploadProtocol =
        parsed.asset_upload_protocol === "relay" ||
        parsed.asset_upload_protocol === "ark_official" ||
        parsed.asset_upload_protocol === "ecloud" ||
        parsed.asset_upload_protocol === "bit_official" ||
        parsed.asset_upload_protocol === "xswj_official" ||
        parsed.asset_upload_protocol === "byteplus_official" ||
        parsed.asset_upload_protocol === "baidu_databuilder" ||
        parsed.asset_upload_protocol === "qihoo360"
          ? parsed.asset_upload_protocol
          : "";
      assetUploadPath = String(parsed.asset_upload_path || "");
      assetQueryPath = String(parsed.asset_query_path || "");
      assetAk = String(parsed.asset_ak || "");
      assetSk = String(parsed.asset_sk || "");
      assetGroupId = String(parsed.asset_group_id || "");
      assetProjectName = String(parsed.asset_project_name || "");
      assetRegion = String(parsed.asset_region || "");
      assetEndpoint = String(parsed.asset_endpoint || "");
      assetAuthMode =
        parsed.asset_auth_mode === "v4" || parsed.asset_auth_mode === "bearer"
          ? parsed.asset_auth_mode
          : "";
    } catch (error) {
      // eslint-disable-next-line no-console
      console.error("Failed to parse channel settings:", error);
    }
  }

  // 旧渠道没有路由元数据时，从 mapped model 的现有 4K 黑名单回填，
  // 避免首次保存把历史上支持 4K 的映射行改成不支持。
  const modelRouteConfigs: NonNullable<
    ChannelFormValues["model_route_configs"]
  > = {};
  try {
    const mapping = channel.model_mapping
      ? JSON.parse(channel.model_mapping)
      : {};
    if (isJsonObjectValue(mapping)) {
      for (const [source, target] of Object.entries(mapping)) {
        if (typeof target !== "string") continue;
        const existing = extraSettings.model_route_configs?.[source];
        const blocked4k = (
          extraSettings.resolution_blacklist[target] || []
        ).some((resolution) => resolution.trim().toLowerCase() === "4k");
        modelRouteConfigs[source] = {
          priority:
            typeof existing?.priority === "number"
              ? existing.priority
              : undefined,
          supports_4k:
            typeof existing?.supports_4k === "boolean"
              ? existing.supports_4k
              : !blocked4k,
        };
      }
    }
  } catch {
    // model_mapping 的格式错误由表单校验提示，这里保留原始值供用户修正。
  }

  return {
    name: channel.name || "",
    type: channel.type,
    base_url: channel.base_url || "",
    key: channel.key || "", // 回显密钥（后端仅对敏感写权限角色下发），供编辑时区分多密钥
    openai_organization: channel.openai_organization || "",
    models: channel.models || "",
    group: parseGroups(channel.group || "default"),
    model_mapping: channel.model_mapping || "",
    priority: channel.priority || 0,
    weight: channel.weight || 0,
    test_model: channel.test_model || "",
    auto_ban: channel.auto_ban ?? 1,
    status: channel.status,
    status_code_mapping: channel.status_code_mapping || "",
    tag: channel.tag || "",
    remark: channel.remark || "",
    info: channel.info || "",
    setting: channel.setting || "",
    param_override: channel.param_override || "",
    header_override: channel.header_override || "",
    settings: channel.settings || "{}",
    other: channel.other || "",
    multi_key_mode: "single",
    multi_key_type: channel.channel_info.multi_key_mode || "random",
    batch_add_set_key_prefix_2_name: false,
    key_mode: "replace", // 回显完整密钥列表后默认覆盖，所见即所得；仍可手动切追加
    // Channel extra settings
    ...extraSettings,
    model_route_configs: modelRouteConfigs,
    // Type-specific settings
    is_enterprise_account: isEnterpriseAccount,
    vertex_key_type: vertexKeyType,
    vertex_project_id: vertexProjectId,
    vertex_api_version: vertexApiVersion,
    azure_responses_version: azureResponsesVersion,
    aws_key_type: awsKeyType,
    aws_api_type: awsApiType,
    allow_service_tier: allowServiceTier,
    disable_store: disableStore,
    allow_include_obfuscation: allowIncludeObfuscation,
    allow_inference_geo: allowInferenceGeo,
    allow_speed: allowSpeed,
    claude_beta_query: claudeBetaQuery,
    ollama_openai_chat: ollamaOpenAIChat,
    disable_task_polling_sleep: disableTaskPollingSleep,
    allow_safety_identifier: allowSafetyIdentifier,
    upstream_model_update_check_enabled: upstreamModelUpdateCheckEnabled,
    upstream_model_update_auto_sync_enabled: upstreamModelUpdateAutoSyncEnabled,
    upstream_model_update_ignored_models: upstreamModelUpdateIgnoredModels,
    upstream_test_mode: upstreamTestMode,
    upstream_test_trial_quota_usd: upstreamTestTrialQuotaUsd,
    upstream_test_commercial_at: upstreamTestCommercialAt,
    advanced_custom: advancedCustom,
    // Asset library settings
    asset_upload_protocol: assetUploadProtocol,
    asset_upload_path: assetUploadPath,
    asset_query_path: assetQueryPath,
    asset_ak: assetAk,
    asset_sk: assetSk,
    asset_group_id: assetGroupId,
    asset_project_name: assetProjectName,
    asset_region: assetRegion,
    asset_endpoint: assetEndpoint,
    asset_auth_mode: assetAuthMode,
    plugin_config: pluginConfig,
    plugin_routes: pluginRoutes,
    plugin_config_draft: null,
  };
}

/**
 * Build the setting JSON string from form extra settings
 */
export function buildSettingJSON(formData: ChannelFormValues): string {
  const settingObj: Record<string, unknown> = {
    task_plugin_key:
      formData.type === CHANNEL_TYPE_TASK_PLUGIN
        ? formData.task_plugin_key?.trim() || ""
        : undefined,
    task_extend_plugin_keys:
      formData.type === CHANNEL_TYPE_NEW_API &&
      formData.task_extend_plugin_keys?.length
        ? formData.task_extend_plugin_keys
        : undefined,
    request_plugins: formData.request_plugins?.length
      ? formData.request_plugins
      : undefined,
    force_format: formData.force_format || false,
    thinking_to_content: formData.thinking_to_content || false,
    proxy: formData.proxy?.trim() || "",
    pass_through_body_enabled: formData.pass_through_body_enabled === true,
    // A plugin channel shows the switch only when its plugin can serve it.
    responses_websocket_enabled:
      (supportsResponsesWebSocket(formData.type) ||
        formData.type === CHANNEL_TYPE_TASK_PLUGIN) &&
      formData.responses_websocket_enabled === true,
    system_prompt: formData.system_prompt || "",
    system_prompt_override: formData.system_prompt_override || false,
  };

  const protocol = normalizeHttpProtocol(formData.http_protocol);
  const shards =
    protocol === HTTP_PROTOCOL_HTTP1
      ? 1
      : normalizeHttp2ConnectionShards(formData.http2_connection_shards);

  // Omit defaults so unchanged channels keep equivalent JSON.
  if (protocol === HTTP_PROTOCOL_HTTP1) {
    settingObj.http_protocol = HTTP_PROTOCOL_HTTP1;
  } else if (shards > 1) {
    settingObj.http2_connection_shards = shards;
  }
  if (formData.tls_insecure_skip_verify === true) {
    settingObj.tls_insecure_skip_verify = true;
  }
  if (formData.no_charge_empty_failure === true) {
    settingObj.no_charge_empty_failure = true;
  }
  const blacklist: Record<string, string[]> = {};
  for (const [model, resolutions] of Object.entries(
    formData.resolution_blacklist || {},
  )) {
    const cleaned = [
      ...new Set(
        (resolutions || []).map((r) => r.trim().toLowerCase()).filter(Boolean),
      ),
    ];
    if (cleaned.length > 0) blacklist[model] = cleaned;
  }

  // 路由配置只跟随当前 model_mapping 的原始模型保存。mapped model 的 4K
  // 黑名单继续同步给 C 端选路，未出现在映射里的旧黑名单条目原样保留。
  const routeConfigs: Record<string, unknown> = {};
  try {
    const mapping = formData.model_mapping?.trim()
      ? JSON.parse(formData.model_mapping)
      : {};
    if (isJsonObjectValue(mapping)) {
      for (const [source, targetValue] of Object.entries(mapping)) {
        const config = formData.model_route_configs?.[source];
        if (!config || typeof targetValue !== "string") continue;
        routeConfigs[source] = {
          priority: config.priority,
          supports_4k: config.supports_4k,
        };

        const target = targetValue.trim();
        if (!target) continue;
        const resolutions = new Set(blacklist[target] || []);
        if (config.supports_4k) {
          resolutions.delete("4k");
        } else {
          resolutions.add("4k");
        }
        if (resolutions.size > 0) {
          blacklist[target] = [...resolutions];
        } else {
          delete blacklist[target];
        }
      }
    }
  } catch {
    // model_mapping 的格式错误会阻止提交，这里不覆盖已有黑名单。
  }
  if (Object.keys(blacklist).length > 0) {
    settingObj.resolution_blacklist = blacklist;
  }
  if (Object.keys(routeConfigs).length > 0) {
    settingObj.model_route_configs = routeConfigs;
  }
  return JSON.stringify(settingObj);
}

/**
 * Build the settings JSON string (for type-specific config like vertex_key_type)
 */
function buildSettingsJSON(formData: ChannelFormValues): string {
  let settingsObj: Record<string, unknown> = {};

  // Try to parse existing settings first
  if (formData.settings && formData.settings !== "{}") {
    try {
      settingsObj = JSON.parse(formData.settings);
    } catch (error) {
      // eslint-disable-next-line no-console
      console.error("Failed to parse existing settings:", error);
    }
  }

  // Add vertex_key_type for Vertex AI channels (type 41)
  if (formData.type === 41) {
    settingsObj.vertex_key_type = formData.vertex_key_type || "json";
    const vertexProjectId = formData.vertex_project_id?.trim();
    if (settingsObj.vertex_key_type === "api_key" && vertexProjectId) {
      settingsObj.vertex_project_id = vertexProjectId;
    } else {
      delete settingsObj.vertex_project_id;
    }
    settingsObj.vertex_api_version = formData.vertex_api_version || "v1";
  } else {
    delete settingsObj.vertex_key_type;
    delete settingsObj.vertex_project_id;
    delete settingsObj.vertex_api_version;
  }

  // Add azure_responses_version for Azure channels (type 3)
  if (formData.type === 3 && formData.azure_responses_version) {
    settingsObj.azure_responses_version = formData.azure_responses_version;
  } else if ("azure_responses_version" in settingsObj) {
    delete settingsObj.azure_responses_version;
  }

  // Add enterprise account setting for OpenRouter (type 20)
  if (formData.type === 20) {
    settingsObj.openrouter_enterprise = formData.is_enterprise_account === true;
  } else if ("openrouter_enterprise" in settingsObj) {
    delete settingsObj.openrouter_enterprise;
  }

  // AWS interface selection is opt-in; existing channels retain InvokeModel.
  if (formData.type === 33) {
    settingsObj.aws_key_type = formData.aws_key_type || "ak_sk";
    settingsObj.aws_api_type = formData.aws_api_type || "invoke_model";
  } else {
    delete settingsObj.aws_key_type;
    delete settingsObj.aws_api_type;
  }

  // Field passthrough controls:
  // - OpenAI, Anthropic, Codex, and New API: allow_service_tier
  // - OpenAI request fields: OpenAI, Codex, and New API
  // - Claude request fields: Anthropic and New API
  if (FIELD_PASSTHROUGH_TYPES.has(formData.type)) {
    settingsObj.allow_service_tier = formData.allow_service_tier === true;
  } else if ("allow_service_tier" in settingsObj) {
    delete settingsObj.allow_service_tier;
  }

  if (OPENAI_FIELD_PASSTHROUGH_TYPES.has(formData.type)) {
    settingsObj.disable_store = formData.disable_store === true;
    settingsObj.allow_safety_identifier =
      formData.allow_safety_identifier === true;
    settingsObj.allow_include_obfuscation =
      formData.allow_include_obfuscation === true;
  } else {
    if ("disable_store" in settingsObj) {
      delete settingsObj.disable_store;
    }
    if ("allow_safety_identifier" in settingsObj) {
      delete settingsObj.allow_safety_identifier;
    }
    if ("allow_include_obfuscation" in settingsObj) {
      delete settingsObj.allow_include_obfuscation;
    }
  }

  if (
    OPENAI_FIELD_PASSTHROUGH_TYPES.has(formData.type) ||
    CLAUDE_FIELD_PASSTHROUGH_TYPES.has(formData.type)
  ) {
    settingsObj.allow_inference_geo = formData.allow_inference_geo === true;
  } else if ("allow_inference_geo" in settingsObj) {
    delete settingsObj.allow_inference_geo;
  }

  if (CLAUDE_FIELD_PASSTHROUGH_TYPES.has(formData.type)) {
    settingsObj.allow_speed = formData.allow_speed === true;
  } else if ("allow_speed" in settingsObj) {
    delete settingsObj.allow_speed;
  }

  // Only the Anthropic adaptor supports forcing the Claude beta query.
  if (formData.type === 14) {
    settingsObj.claude_beta_query = formData.claude_beta_query === true;
  } else if ("claude_beta_query" in settingsObj) {
    delete settingsObj.claude_beta_query;
  }

  // Only the Ollama adaptor can switch chat completions to the OpenAI-compatible endpoint.
  if (formData.type === CHANNEL_TYPE_OLLAMA) {
    settingsObj.ollama_openai_chat = formData.ollama_openai_chat === true;
  } else if ("ollama_openai_chat" in settingsObj) {
    delete settingsObj.ollama_openai_chat;
  }

  settingsObj.disable_task_polling_sleep =
    formData.disable_task_polling_sleep === true;

  // Upstream model update settings (for model-fetchable channel types; a
  // plugin channel shows them when its plugin can list models)
  if (
    MODEL_FETCHABLE_TYPES.has(formData.type) ||
    formData.type === CHANNEL_TYPE_TASK_PLUGIN
  ) {
    settingsObj.upstream_model_update_check_enabled =
      formData.upstream_model_update_check_enabled === true;
    settingsObj.upstream_model_update_auto_sync_enabled =
      settingsObj.upstream_model_update_check_enabled === true &&
      formData.upstream_model_update_auto_sync_enabled === true;
    settingsObj.upstream_model_update_ignored_models = [
      ...new Set(
        String(formData.upstream_model_update_ignored_models || "")
          .split(",")
          .map((model) => model.trim())
          .filter(Boolean),
      ),
    ];
    if (
      !Array.isArray(settingsObj.upstream_model_update_last_detected_models) ||
      settingsObj.upstream_model_update_check_enabled !== true
    ) {
      settingsObj.upstream_model_update_last_detected_models = [];
    }
    if (typeof settingsObj.upstream_model_update_last_check_time !== "number") {
      settingsObj.upstream_model_update_last_check_time = 0;
    }
  }

  // Upstream test period: only the active mode's parameter is persisted so a
  // stale value from the other mode never leaks into backend validation.
  if (formData.upstream_test_mode === "quota") {
    settingsObj.upstream_test = {
      mode: "quota",
      trial_quota_usd: formData.upstream_test_trial_quota_usd || 0,
    };
  } else if (formData.upstream_test_mode === "time") {
    settingsObj.upstream_test = {
      mode: "time",
      commercial_at: formData.upstream_test_commercial_at || 0,
    };
  } else if ("upstream_test" in settingsObj) {
    delete settingsObj.upstream_test;
  }

  if (formData.type === CHANNEL_TYPE_ADVANCED_CUSTOM) {
    const advancedCustomConfig = parseAdvancedCustomConfig(
      formData.advanced_custom,
    );
    if (advancedCustomConfig) {
      settingsObj.advanced_custom = advancedCustomConfig;
    }
  } else if ("advanced_custom" in settingsObj) {
    delete settingsObj.advanced_custom;
  }

  // Asset library settings (Volcengine Ark Native, type 59)
  const assetSettingKeys = [
    "asset_upload_protocol",
    "asset_upload_path",
    "asset_query_path",
    "asset_ak",
    "asset_sk",
    "asset_group_id",
    "asset_project_name",
    "asset_region",
    "asset_endpoint",
    "asset_auth_mode",
  ] as const;
  if (
    (formData.type === 59 || formData.type === 61) &&
    formData.asset_upload_protocol
  ) {
    settingsObj.asset_upload_protocol = formData.asset_upload_protocol;
    if (formData.asset_upload_path?.trim()) {
      settingsObj.asset_upload_path = formData.asset_upload_path.trim();
    } else {
      delete settingsObj.asset_upload_path;
    }
    if (formData.asset_query_path?.trim()) {
      settingsObj.asset_query_path = formData.asset_query_path.trim();
    } else {
      delete settingsObj.asset_query_path;
    }
    if (
      formData.asset_upload_protocol === "ark_official" ||
      formData.asset_upload_protocol === "bit_official" ||
      formData.asset_upload_protocol === "xswj_official" ||
      formData.asset_upload_protocol === "byteplus_official" ||
      formData.asset_upload_protocol === "baidu_databuilder"
    ) {
      settingsObj.asset_ak = (formData.asset_ak || "").trim();
      settingsObj.asset_sk = (formData.asset_sk || "").trim();
      settingsObj.asset_group_id = formData.asset_group_id || "";
      settingsObj.asset_project_name = formData.asset_project_name || "";
      settingsObj.asset_region = formData.asset_region?.trim() || "";
    }
    if (formData.asset_upload_protocol === "ecloud") {
      settingsObj.asset_ak = (formData.asset_ak || "").trim();
      settingsObj.asset_sk = (formData.asset_sk || "").trim();
      settingsObj.asset_group_id = formData.asset_group_id || "";
    }
    // 360 智脑用渠道密钥做 Bearer 鉴权，仅需可选的素材库 GroupId 与 ProjectName，
    // 不涉及 AK/SK、区域与网关地址。
    if (formData.asset_upload_protocol === "qihoo360") {
      settingsObj.asset_group_id = formData.asset_group_id || "";
      settingsObj.asset_project_name = formData.asset_project_name || "";
    }
    // 素材网关地址只有「火山官方」协议可自定义（用于方舟兼容网关，如百度智能云）；
    // tokenbit / 星枢无极 / 移动云的网关是各自固定服务，落库也只会被后端忽略。
    if (
      formData.asset_upload_protocol === "ark_official" &&
      formData.asset_endpoint?.trim()
    ) {
      settingsObj.asset_endpoint = formData.asset_endpoint.trim();
    } else {
      delete settingsObj.asset_endpoint;
    }
    // 鉴权方式只有「火山官方」协议可选（方舟兼容网关不一定照搬火山的 AK/SK
    // 签名，如百度智能云 aigw 只认 API Key）；bearer 以外的值一律不落库，
    // 后端留空即按 V4 签名处理。
    if (
      formData.asset_upload_protocol === "ark_official" &&
      formData.asset_auth_mode === "bearer"
    ) {
      settingsObj.asset_auth_mode = "bearer";
    } else {
      delete settingsObj.asset_auth_mode;
    }
  } else {
    for (const key of assetSettingKeys) {
      if (key in settingsObj) delete settingsObj[key];
    }
  }

  // Only set values are kept; the plugin's defaults apply to the rest.
  if (
    formData.type === CHANNEL_TYPE_TASK_PLUGIN &&
    Object.keys(formData.plugin_config ?? {}).length > 0
  ) {
    settingsObj.plugin_config = formData.plugin_config;
  } else {
    delete settingsObj.plugin_config;
  }
  if (
    formData.type === CHANNEL_TYPE_TASK_PLUGIN &&
    Object.keys(formData.plugin_routes ?? {}).length > 0
  ) {
    settingsObj.plugin_routes = formData.plugin_routes;
  } else {
    delete settingsObj.plugin_routes;
  }

  return JSON.stringify(settingsObj);
}

function normalizeBaseUrl(value: string | undefined): string {
  return String(value || "")
    .trim()
    .replace(/\/+$/, "");
}

/**
 * Transform form data to API payload for creating channel
 */
export function transformFormDataToCreatePayload(formData: ChannelFormValues): {
  mode: "single" | "batch" | "multi_to_single";
  multi_key_mode?: "random" | "polling";
  batch_add_set_key_prefix_2_name?: boolean;
  channel: Partial<Channel>;
} {
  const mode = formData.multi_key_mode || "single";

  const channel: Partial<Channel> = {
    name: formData.name,
    type: formData.type,
    base_url: normalizeBaseUrl(formData.base_url) || null,
    key: formData.key,
    openai_organization: formData.openai_organization || null,
    models: formData.models,
    group: formatGroups(formData.group),
    model_mapping: formData.model_mapping || null,
    priority: formData.priority || null,
    weight: formData.weight || null,
    test_model: formData.test_model || null,
    auto_ban: formData.auto_ban ?? 1,
    status: formData.status,
    status_code_mapping: formData.status_code_mapping || null,
    tag: formData.tag || null,
    remark: formData.remark || "",
    info: formData.info || "",
    setting: buildSettingJSON(formData),
    param_override: formData.param_override || null,
    header_override: formData.header_override || null,
    settings: buildSettingsJSON(formData),
    other: formData.other || "",
  };

  // Clean up empty strings to null for optional fields
  Object.keys(channel).forEach((key) => {
    if (channel[key as keyof typeof channel] === "") {
      (channel as Record<string, unknown>)[key] = null;
    }
  });

  return {
    mode,
    multi_key_mode:
      mode === "multi_to_single" ? formData.multi_key_type : undefined,
    batch_add_set_key_prefix_2_name:
      mode === "batch" ? formData.batch_add_set_key_prefix_2_name : undefined,
    channel,
  };
}

/**
 * Transform form data to API payload for updating channel
 */
export function transformFormDataToUpdatePayload(
  formData: ChannelFormValues,
  channelId: number,
): Partial<Channel> {
  const payload: Partial<Channel> = {
    id: channelId,
    name: formData.name,
    type: formData.type,
    base_url: normalizeBaseUrl(formData.base_url) || null,
    openai_organization: formData.openai_organization || null,
    models: formData.models,
    group: formatGroups(formData.group),
    model_mapping: formData.model_mapping || null,
    priority: formData.priority ?? 0,
    weight: formData.weight ?? 0,
    test_model: formData.test_model || null,
    auto_ban: formData.auto_ban ?? 1,
    status_code_mapping: formData.status_code_mapping || null,
    tag: formData.tag || null,
    remark: formData.remark || "",
    info: formData.info || "",
    setting: buildSettingJSON(formData),
    param_override: formData.param_override || null,
    header_override: formData.header_override || null,
    settings: buildSettingsJSON(formData),
    other: formData.other || "",
  };

  // Only include key if it was changed (not empty)
  if (formData.key && formData.key.trim()) {
    payload.key = formData.key;
  }

  // Clean up empty strings to null for optional fields
  Object.keys(payload).forEach((key) => {
    if (payload[key as keyof typeof payload] === "") {
      (payload as Record<string, unknown>)[key] = null;
    }
  });

  // Send explicit empty strings for nullable fields so GORM updates can clear them.
  payload.base_url = normalizeBaseUrl(formData.base_url) || "";
  payload.openai_organization = formData.openai_organization || "";
  payload.test_model = formData.test_model || "";
  payload.tag = formData.tag || "";
  payload.remark = formData.remark || "";
  payload.info = formData.info || "";
  payload.model_mapping = formData.model_mapping || "";
  payload.status_code_mapping = formData.status_code_mapping || "";
  payload.param_override = formData.param_override || "";
  payload.header_override = formData.header_override || "";

  return payload;
}

// ============================================================================
// Validation Helpers
// ============================================================================

/**
 * Validate JSON string
 */
export function validateJSON(value: string): boolean {
  if (!value || value.trim() === "") return true;
  try {
    JSON.parse(value);
    return true;
  } catch {
    return false;
  }
}

/**
 * Validate model mapping format
 */
export function validateModelMapping(value: string): boolean {
  if (!value || value.trim() === "") return true;
  return validateJSON(value);
}

/**
 * Parse models string to array
 */
export function parseModels(models: string): string[] {
  if (!models) return [];
  return models
    .split(",")
    .map((m) => m.trim())
    .filter((m) => m.length > 0);
}

/**
 * Parse groups string to array
 */
export function parseGroups(groups: string): string[] {
  if (!groups) return [];
  return groups
    .split(",")
    .map((g) => g.trim())
    .filter((g) => g.length > 0);
}

/**
 * Format models array to string
 */
export function formatModels(models: string[]): string {
  return models.join(",");
}

/**
 * Format groups array to string
 */
export function formatGroups(groups: string[]): string {
  return groups.join(",");
}
