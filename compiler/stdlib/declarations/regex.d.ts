/** 编译后的不可变线性时间（RE2）正则表达式句柄。 */
export interface Regex {
  readonly _regexBrand: string;
  readonly _pattern: string;
}

/** 正则编译的显式结果对象。 */
export interface RegexResult<T> {
  readonly ok: boolean;
  readonly value: T;
  readonly error: string;
}

/** 单次正则匹配结果（start/end 为 UTF-16 code unit 偏移，groups[0] 为完整匹配）。 */
export interface RegexMatch {
  readonly matched: boolean;
  readonly text: string;
  readonly start: number;
  readonly end: number;
  readonly groups: string[];
}

/** 按 RE2 线性时间语法编译正则表达式，非法语法返回 ok=false。 */
export declare function regexCompile(pattern: string): RegexResult<Regex>;
/** 按 RE2 语法与标准标志（i/m/s）编译正则表达式，拒绝未知或重复标志。 */
export declare function regexCompileWithFlags(pattern: string, flags: string): RegexResult<Regex>;
/** 返回已编译正则的规范模式字符串。 */
export declare function regexPattern(re: Regex): string;
/** 判定输入字符串中是否存在匹配。 */
export declare function regexTest(re: Regex, input: string): boolean;
/** 返回首个匹配及捕获组（未命中时 matched=false、start=-1、end=-1）。 */
export declare function regexFind(re: Regex, input: string): RegexMatch;
/** 返回最多 limit 个非重叠匹配（limit < 0 表示全部，limit === 0 返回空数组）。 */
export declare function regexFindAll(re: Regex, input: string, limit: number): RegexMatch[];
/** 仅替换首个匹配（支持 $1/${1}/$$ 捕获组展开）。 */
export declare function regexReplace(re: Regex, input: string, replacement: string): string;
/** 替换全部非重叠匹配（支持 $1/${1}/$$ 捕获组展开）。 */
export declare function regexReplaceAll(re: Regex, input: string, replacement: string): string;
/** 按正则拆分输入字符串（limit <= 0 返回全部，否则最多返回 limit 段）。 */
export declare function regexSplit(re: Regex, input: string, limit: number): string[];
/** 转义字面量中的所有正则元字符。 */
export declare function regexEscape(literal: string): string;
