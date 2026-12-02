import type { Bytes } from "@tynel/bytes";

/** 异步 TCP 监听器句柄。 */
export interface TcpListener {
  readonly _tcpListenerBrand: string;
  readonly _id: number;
  readonly addr: string;
}

/** 异步 TCP/TLS 连接句柄。 */
export interface TcpConn {
  readonly _tcpConnBrand: string;
  readonly _id: number;
  readonly localAddr: string;
  readonly remoteAddr: string;
}

/** 带显式错误描述的网络操作结果对象。 */
export interface NetResult<T> {
  readonly ok: boolean;
  readonly value: T;
  readonly error: string;
}

/** 无返回值的网络操作状态对象。 */
export interface NetStatus {
  readonly ok: boolean;
  readonly error: string;
}

/** 异步连接读取结果（显式区分 EOF 与错误）。 */
export interface NetReadResult {
  readonly ok: boolean;
  readonly data: Bytes;
  readonly eof: boolean;
  readonly error: string;
}

/** 异步解析主机名为 IP 地址数组。 */
export declare function dnsLookup(host: string): Promise<NetResult<string[]>>;
/** 异步监听指定 TCP 地址（支持 :0 随机端口）。 */
export declare function tcpListen(addr: string): Promise<NetResult<TcpListener>>;
/** 异步接受入站 TCP 连接。 */
export declare function tcpAccept(listener: TcpListener): Promise<NetResult<TcpConn>>;
/** 异步幂等关闭 TCP 监听器并释放句柄。 */
export declare function tcpListenerClose(listener: TcpListener): Promise<NetStatus>;
/** 异步建立出站 TCP 连接（timeoutMs <= 0 表示默认 30s 超时）。 */
export declare function tcpConnect(addr: string, timeoutMs: number): Promise<NetResult<TcpConn>>;
/** 异步建立出站 TLS 连接并返回统一 TcpConn 句柄。 */
export declare function tlsConnect(addr: string, serverName: string, insecureSkipVerify: boolean, timeoutMs: number): Promise<NetResult<TcpConn>>;
/** 异步从连接读取最多 maxBytes 字节（上限 16 MiB）。 */
export declare function tcpRead(conn: TcpConn, maxBytes: number): Promise<NetReadResult>;
/** 异步向连接写入全部 Bytes 数据并返回写入字节数。 */
export declare function tcpWrite(conn: TcpConn, data: Bytes): Promise<NetResult<number>>;
/** 异步幂等关闭 TCP/TLS 连接并释放句柄。 */
export declare function tcpClose(conn: TcpConn): Promise<NetStatus>;
