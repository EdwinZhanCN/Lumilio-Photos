import type { components } from "@/lib/http-commons/schema.d.ts";

type Schemas = components["schemas"];

export type DeliveryStatsDTO = Schemas["DeliveryStatsDTO"];
export type QueueErrorSampleDTO = Schemas["QueueErrorSampleDTO"];
export type QueueSummaryDTO = Schemas["QueueSummaryDTO"];
