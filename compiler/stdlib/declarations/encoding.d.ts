import type { Bytes } from "@tynel/bytes";

export interface EncodingResult<T> {
  readonly ok: boolean;
  readonly value: T;
  readonly error: string;
}

export interface QueryEntry {
  readonly key: string;
  readonly value: string;
}

export declare function base64Encode(data: Bytes): string;
export declare function base64Decode(text: string): EncodingResult<Bytes>;
export declare function base64UrlEncode(data: Bytes): string;
export declare function base64UrlDecode(text: string): EncodingResult<Bytes>;
export declare function hexEncode(data: Bytes): string;
export declare function hexDecode(text: string): EncodingResult<Bytes>;
export declare function utf8Encode(text: string): Bytes;
export declare function utf8Decode(data: Bytes): EncodingResult<string>;
export declare function urlEncodeComponent(text: string): string;
export declare function urlDecodeComponent(text: string): EncodingResult<string>;
export declare function urlEncodeQuery(text: string): string;
export declare function urlDecodeQuery(text: string): EncodingResult<string>;
export declare function queryParse(query: string): EncodingResult<QueryEntry[]>;
export declare function queryStringify(entries: QueryEntry[]): string;
