import type { List, Map } from "@tynel/collections";

export interface JsonNull {
  readonly kind: "null";
}

export interface JsonBool {
  readonly kind: "boolean";
  readonly value: boolean;
}

export interface JsonNumber {
  readonly kind: "number";
  readonly value: number;
}

export interface JsonString {
  readonly kind: "string";
  readonly value: string;
}

export interface JsonArray {
  readonly kind: "array";
  readonly items: List<JsonValue>;
}

export interface JsonObject {
  readonly kind: "object";
  readonly entries: Map<string, JsonValue>;
}

export type JsonValue =
  | JsonNull
  | JsonBool
  | JsonNumber
  | JsonString
  | JsonArray
  | JsonObject;

export interface JsonResult<T> {
  readonly ok: boolean;
  readonly value: T;
  readonly errorMessage: string;
  readonly offset: number;
  readonly line: number;
  readonly column: number;
}

export declare function jsonNull(): JsonValue;
export declare function jsonBool(value: boolean): JsonValue;
export declare function jsonNumber(value: number): JsonValue;
export declare function jsonString(value: string): JsonValue;
export declare function jsonArray(items: List<JsonValue>): JsonValue;
export declare function jsonObject(entries: Map<string, JsonValue>): JsonValue;
export declare function parseJson(input: string): JsonResult<JsonValue>;
export declare function stringifyJson(val: JsonValue): JsonResult<string>;
export declare function stringifyJsonPretty(val: JsonValue, indent: number): JsonResult<string>;
