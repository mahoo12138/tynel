// Package natives 定义 Tynel Native ABI 的绑定契约。
//
// 它用稳定的逻辑 Native ID（如 "tynel.math.sin"）把编译器标准库与后端支持函数
// 解耦：前端、NIR 与校验器只认识这份契约，不出现 Go 包名或符号名。
package natives

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

const (
	// Name 是 Native ABI 的稳定标识。
	Name = "tynel-native-abi"
	// Version 是当前 Native ABI 版本。已有绑定签名或语义变化时递增。
	Version = 1
	// DefaultTarget 是当前已验证的目标平台。
	DefaultTarget = "darwin/arm64"
)

// 内置值类型标签，与 nir.TypeNumber..TypeNever 的内置 ID 保持一致。
// 这样 natives 保持零依赖叶包，具体相等性由 nir 包单元测试断言。
const (
	TypeNumber = 1
	TypeBool   = 2
	TypeVoid   = 3
	TypeString = 4
)

// Effect 描述一个原生绑定的可观察副作用分类。
type Effect string

const (
	// EffectPure 表示无 I/O、无可变全局状态的纯计算。
	EffectPure Effect = "pure"
	// EffectIO 表示会向标准流或外部通道读写数据的原生操作。
	EffectIO Effect = "io"
	// EffectProcess 表示读取进程上下文或控制进程生命周期的原生操作。
	EffectProcess Effect = "process"
	// EffectAlloc 表示分配带独立身份的堆容器或快照复制。
	EffectAlloc Effect = "alloc"
	// EffectRead 表示读取可变堆容器状态的操作。
	EffectRead Effect = "read"
	// EffectMutate 表示原地修改可变堆容器的操作。
	EffectMutate Effect = "mutate"
	// EffectClock 表示读取系统时钟或挂起等待时间的原生操作。
	EffectClock Effect = "clock"
)

// Valid 报告副作用标签是否为已定义的 Native ABI 分类。
func (e Effect) Valid() bool {
	switch e {
	case EffectPure, EffectIO, EffectProcess, EffectAlloc, EffectRead, EffectMutate, EffectClock:
		return true
	}
	return false
}

// Binding 描述一个注册过的原生函数绑定。
// 固定签名绑定使用 Params/Result；多态或复合集合签名绑定使用 TypeParams/ParamSpecs/ResultSpec。
type Binding struct {
	ID         string   `json:"id"`
	TypeParams []string `json:"typeParams,omitempty"`
	Params     []int    `json:"params,omitempty"`
	Result     int      `json:"result,omitempty"`
	ParamSpecs []string `json:"paramSpecs,omitempty"`
	ResultSpec string   `json:"resultSpec,omitempty"`
	Effect     Effect   `json:"effect"`
	Targets    []string `json:"targets"`
	Doc        string   `json:"doc,omitempty"`
}

// MarshalJSON 保持既有 50 条固定签名绑定与新增集合模式绑定的快照格式稳定。
func (b Binding) MarshalJSON() ([]byte, error) {
	marshalNoEscape := func(v any) ([]byte, error) {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			return nil, err
		}
		return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
	}
	if b.usesSpecs() {
		type specBinding struct {
			ID         string   `json:"id"`
			TypeParams []string `json:"typeParams,omitempty"`
			ParamSpecs []string `json:"paramSpecs"`
			ResultSpec string   `json:"resultSpec"`
			Effect     Effect   `json:"effect"`
			Targets    []string `json:"targets"`
			Doc        string   `json:"doc,omitempty"`
		}
		specs := b.ParamSpecs
		if specs == nil {
			specs = []string{}
		}
		return marshalNoEscape(specBinding{
			ID:         b.ID,
			TypeParams: b.TypeParams,
			ParamSpecs: specs,
			ResultSpec: b.ResultSpec,
			Effect:     b.Effect,
			Targets:    b.Targets,
			Doc:        b.Doc,
		})
	}
	type rawBinding struct {
		ID      string   `json:"id"`
		Params  []int    `json:"params"`
		Result  int      `json:"result"`
		Effect  Effect   `json:"effect"`
		Targets []string `json:"targets"`
		Doc     string   `json:"doc,omitempty"`
	}
	params := b.Params
	if params == nil {
		params = []int{}
	}
	return marshalNoEscape(rawBinding{
		ID:      b.ID,
		Params:  params,
		Result:  b.Result,
		Effect:  b.Effect,
		Targets: b.Targets,
		Doc:     b.Doc,
	})
}

func (b Binding) usesSpecs() bool {
	return b.ResultSpec != "" || len(b.ParamSpecs) > 0 || len(b.TypeParams) > 0
}

// ParamCount 返回绑定声明的形式参数个数。
func (b Binding) ParamCount() int {
	if b.usesSpecs() {
		return len(b.ParamSpecs)
	}
	return len(b.Params)
}

// Snapshot 是 Native ABI 的机器可读契约快照，按 ID 排序输出。
type Snapshot struct {
	SchemaVersion    int          `json:"schemaVersion"`
	Name             string       `json:"name"`
	Version          int          `json:"version"`
	Target           string       `json:"target"`
	SupportedTargets []TargetSpec `json:"supportedTargets"`
	Bindings         []Binding    `json:"bindings"`
}

// VersionString 返回写进构建记录与快照的版本标识。
func VersionString() string {
	return fmt.Sprintf("%s/%d", Name, Version)
}

var registry = buildRegistry()

func buildRegistry() map[string]Binding {
	targets := SupportedTargetNames()
	type bindingSpec struct {
		id     string
		params []int
		result int
		doc    string
	}
	num1 := []int{TypeNumber}
	num2 := []int{TypeNumber, TypeNumber}
	num3 := []int{TypeNumber, TypeNumber, TypeNumber}
	bool1 := []int{TypeBool}
	bool2 := []int{TypeBool, TypeBool}
	boolStr := []int{TypeBool, TypeString}
	str1 := []int{TypeString}
	strNum := []int{TypeString, TypeNumber}
	strNum2 := []int{TypeString, TypeNumber, TypeNumber}
	str2 := []int{TypeString, TypeString}
	str3 := []int{TypeString, TypeString, TypeString}
	str2Num := []int{TypeString, TypeString, TypeNumber}
	strNumStr := []int{TypeString, TypeNumber, TypeString}

	pureSpecs := []bindingSpec{
		// @tynel/math (22)
		{"tynel.math.abs", num1, TypeNumber, "绝对值"},
		{"tynel.math.acos", num1, TypeNumber, "反余弦"},
		{"tynel.math.asin", num1, TypeNumber, "反正弦"},
		{"tynel.math.atan", num1, TypeNumber, "反正切"},
		{"tynel.math.ceil", num1, TypeNumber, "向上取整"},
		{"tynel.math.cos", num1, TypeNumber, "余弦"},
		{"tynel.math.exp", num1, TypeNumber, "自然指数 e^x"},
		{"tynel.math.floor", num1, TypeNumber, "向下取整"},
		{"tynel.math.log", num1, TypeNumber, "自然对数 ln(x)"},
		{"tynel.math.log10", num1, TypeNumber, "以 10 为底的对数"},
		{"tynel.math.log2", num1, TypeNumber, "以 2 为底的对数"},
		{"tynel.math.round", num1, TypeNumber, "ECMA-262 向正无穷舍入并保留 -0"},
		{"tynel.math.sign", num1, TypeNumber, "符号函数（保留 ±0 与 NaN）"},
		{"tynel.math.sin", num1, TypeNumber, "正弦"},
		{"tynel.math.sqrt", num1, TypeNumber, "平方根（负数返回 NaN，-0 返回 -0）"},
		{"tynel.math.tan", num1, TypeNumber, "正切"},
		{"tynel.math.trunc", num1, TypeNumber, "向零截断小数部分"},
		{"tynel.math.atan2", num2, TypeNumber, "二维反正切 atan2(y, x)"},
		{"tynel.math.hypot", num2, TypeNumber, "欧几里得范数 sqrt(a^2 + b^2)"},
		{"tynel.math.max", num2, TypeNumber, "双参数较大值（处理 ±0 与 NaN）"},
		{"tynel.math.min", num2, TypeNumber, "双参数较小值（处理 ±0 与 NaN）"},
		{"tynel.math.pow", num2, TypeNumber, "ECMA-262 幂运算（base^exponent）"},

		// @tynel/text scalar bindings (30; composite/StringBuilder/TextResult bindings in specBindings)
		{"tynel.text.char_at", strNum, TypeString, "返回指定 UTF-16 code unit 下标的单码元字符串；越界返回空串"},
		{"tynel.text.char_code_at", strNum, TypeNumber, "返回指定 UTF-16 code unit 的 16 位编码；越界返回 NaN"},
		{"tynel.text.ends_with", str2, TypeBool, "判定字符串是否以指定 UTF-16 子串结尾"},
		{"tynel.text.ends_with_at", str2Num, TypeBool, "在指定终止 UTF-16 长度处判定前缀结尾匹配"},
		{"tynel.text.format_bool", bool1, TypeString, "将布尔值格式化为 \"true\" 或 \"false\""},
		{"tynel.text.format_number", num1, TypeString, "按 ECMA-262 Number::toString 规则将数字格式化为字符串"},
		{"tynel.text.from_char_code", num1, TypeString, "按 ECMA-262 ToUint16 构造单 UTF-16 code unit 字符串"},
		{"tynel.text.includes", str2, TypeBool, "判定字符串是否包含指定 UTF-16 子串"},
		{"tynel.text.includes_from", str2Num, TypeBool, "从指定 UTF-16 起始下标判定是否包含子串"},
		{"tynel.text.index_of", str2, TypeNumber, "返回首次匹配的 UTF-16 code unit 下标，未命中返回 -1"},
		{"tynel.text.index_of_from", str2Num, TypeNumber, "从指定 UTF-16 起始下标正向查找子串"},
		{"tynel.text.last_index_of", str2, TypeNumber, "从末尾反向查找子串并按 UTF-16 下标返回"},
		{"tynel.text.last_index_of_from", str2Num, TypeNumber, "从指定 UTF-16 下标反向查找子串（NaN 视为末尾）"},
		{"tynel.text.pad_end", strNumStr, TypeString, "按 ECMA-262 UTF-16 码元长度在字符串末尾补齐"},
		{"tynel.text.pad_start", strNumStr, TypeString, "按 ECMA-262 UTF-16 码元长度在字符串开头补齐"},
		{"tynel.text.repeat", strNum, TypeString, "按整数次数重复字符串；负数或 +Inf 按运行时数据错误退出 6"},
		{"tynel.text.replace", str3, TypeString, "纯字面替换首次出现的子串（不解释正则替换模式）"},
		{"tynel.text.replace_all", str3, TypeString, "纯字面替换全部非重叠出现的子串（不解释正则替换模式）"},
		{"tynel.text.slice", strNum2, TypeString, "按 ECMA-262 slice 规则复制 UTF-16 子串（支持负下标）"},
		{"tynel.text.slice_from", strNum, TypeString, "从指定 UTF-16 下标起复制到末尾（支持负下标）"},
		{"tynel.text.starts_with", str2, TypeBool, "判定字符串是否以指定 UTF-16 子串开头"},
		{"tynel.text.starts_with_at", str2Num, TypeBool, "从指定 UTF-16 起始下标判定前缀匹配"},
		{"tynel.text.substring", strNum2, TypeString, "按 ECMA-262 substring 规则复制 UTF-16 子串（自动交换乱序端点）"},
		{"tynel.text.substring_from", strNum, TypeString, "按 ECMA-262 substring 规则从起点复制到末尾"},
		{"tynel.text.to_lower_case", str1, TypeString, "按 Unicode 规则将字符串转为小写（保留孤立 UTF-16 代理项）"},
		{"tynel.text.to_upper_case", str1, TypeString, "按 Unicode 规则将字符串转为大写（保留孤立 UTF-16 代理项）"},
		{"tynel.text.trim", str1, TypeString, "移除首尾 ECMA-262 空白与行终结符"},
		{"tynel.text.trim_end", str1, TypeString, "移除尾部 ECMA-262 空白与行终结符"},
		{"tynel.text.trim_start", str1, TypeString, "移除头部 ECMA-262 空白与行终结符"},
		{"tynel.text.utf8_byte_len", str1, TypeNumber, "计算将 UTF-16 字符串编码为 UTF-8 后的精确字节长度"},

		// @tynel/path (9 scalar bindings; join_all / parse / format in specBindings)
		{"tynel.path.basename", str1, TypeString, "按 POSIX 规则返回路径末段文件名"},
		{"tynel.path.basename_without_ext", str2, TypeString, "返回移除指定后缀后的路径末段文件名"},
		{"tynel.path.dirname", str1, TypeString, "按 POSIX 规则返回父目录路径"},
		{"tynel.path.extname", str1, TypeString, "按 POSIX 规则返回扩展名（保留点号，忽略孤立前缀点）"},
		{"tynel.path.is_absolute", str1, TypeBool, "判定路径是否以 '/' 开头"},
		{"tynel.path.join", str2, TypeString, "按 POSIX 规则拼接并规范化两段路径"},
		{"tynel.path.normalize", str1, TypeString, "按 POSIX 规则规范化路径中的 '.'、'..' 与多余 '/'"},
		{"tynel.path.relative", str2, TypeString, "按纯词法 POSIX 规则计算 from 到 to 的相对路径"},
		{"tynel.path.resolve_from", str2, TypeString, "以显式 base 为基准按 POSIX 规则解析目标路径"},
	}

	processSpecs := []bindingSpec{
		// @tynel/process (3)
		{"tynel.process.arg_count", []int{}, TypeNumber, "返回用户命令行参数个数（os.Args[1:] 长度）"},
		{"tynel.process.arg_at", num1, TypeString, "返回指定下标的用户命令行参数（越界或非整数按数据错误退出 6）"},
		{"tynel.process.exit", num1, TypeVoid, "以受控整数退出码 [0, 255] 结束当前进程（非法退出码按状态 6 退出）"},

		// @tynel/test (10)
		{"tynel.test.assert", boolStr, TypeVoid, "断言布尔条件为 true；为 false 时输出原因并以退出码 7 终止当前测试"},
		{"tynel.test.assert_approx", num3, TypeVoid, "断言两数值之差绝对值不超过非负有限误差上限；否则以退出码 7 终止当前测试"},
		{"tynel.test.assert_equal_bool", bool2, TypeVoid, "断言两个布尔值相等；不等时以退出码 7 终止当前测试"},
		{"tynel.test.assert_equal_number", num2, TypeVoid, "按 IEEE 754 === 语义断言两个数值相等；不等时以退出码 7 终止当前测试"},
		{"tynel.test.assert_equal_string", str2, TypeVoid, "按 UTF-16 code unit 序列严格断言两个字符串相等；不等时以退出码 7 终止当前测试"},
		{"tynel.test.assert_false", bool1, TypeVoid, "断言布尔值为 false；否则以退出码 7 终止当前测试"},
		{"tynel.test.assert_not_equal_number", num2, TypeVoid, "断言两个数值不相等；相等时以退出码 7 终止当前测试"},
		{"tynel.test.assert_not_equal_string", str2, TypeVoid, "断言两个字符串不相等；相等时以退出码 7 终止当前测试"},
		{"tynel.test.assert_true", bool1, TypeVoid, "断言布尔值为 true；否则以退出码 7 终止当前测试"},
		{"tynel.test.fail", str1, TypeVoid, "无条件报告断言失败消息并以退出码 7 终止当前测试"},
	}

	ioSpecs := []bindingSpec{
		// @tynel/io (4)
		{"tynel.io.write_stdout", str1, TypeVoid, "将 UTF-16 文本转为 UTF-8 直接写入标准输出（不换行）"},
		{"tynel.io.write_stdout_line", str1, TypeVoid, "将 UTF-16 文本转为 UTF-8 并换行写入标准输出"},
		{"tynel.io.write_stderr", str1, TypeVoid, "将 UTF-16 文本转为 UTF-8 直接写入标准错误（不换行）"},
		{"tynel.io.write_stderr_line", str1, TypeVoid, "将 UTF-16 文本转为 UTF-8 并换行写入标准错误"},

		// @tynel/app (31)
		{"tynel.app.backend_name", []int{}, TypeString, "返回当前活动平台后端名称（如 darwin/arm64 或 fake）"},
		{"tynel.app.is_main_thread", []int{}, TypeBool, "返回当前调用是否位于 OS 主线程"},
		{"tynel.app.quit", []int{}, TypeVoid, "请求退出桌面应用主事件循环"},
		{"tynel.app.create_window", []int{TypeString, TypeNumber, TypeNumber, TypeBool, TypeBool}, TypeNumber, "创建原生桌面窗口并返回稳定窗口 ID（失败返回 0）"},
		{"tynel.app.window_set_title", []int{TypeNumber, TypeString}, TypeVoid, "更新指定窗口的标题文本"},
		{"tynel.app.window_resize", num3, TypeVoid, "调整指定窗口内容区逻辑尺寸（宽、高，单位点）"},
		{"tynel.app.window_show", num1, TypeVoid, "显示指定窗口并置于前景"},
		{"tynel.app.window_hide", num1, TypeVoid, "隐藏指定窗口"},
		{"tynel.app.window_close", num1, TypeVoid, "关闭指定窗口并释放其句柄"},
		{"tynel.app.window_width", num1, TypeNumber, "返回指定窗口当前内容区逻辑宽度"},
		{"tynel.app.window_height", num1, TypeNumber, "返回指定窗口当前内容区逻辑高度"},
		{"tynel.app.window_scale", num1, TypeNumber, "返回指定窗口当前 DPI 缩放因子"},
		{"tynel.app.window_request_frame", num1, TypeVoid, "按需请求下一帧渲染，唤醒暂停中的帧循环"},
		{"tynel.app.window_is_frame_loop_active", num1, TypeBool, "查询指定窗口的帧循环当前是否处于活跃状态"},
		{"tynel.app.window_native_layer", num1, TypeNumber, "返回指定窗口底层原生合成层句柄（macOS 为 CAMetalLayer 指针）"},
		{"tynel.app.poll_event_count", []int{}, TypeNumber, "拉取并缓存本批次输入与窗口事件，返回事件条数"},
		{"tynel.app.poll_event_kind", num1, TypeNumber, "返回已拉取事件批次中指定下标的事件类型码"},
		{"tynel.app.poll_event_window_id", num1, TypeNumber, "返回已拉取事件批次中指定下标关联的窗口 ID"},
		{"tynel.app.poll_event_x", num1, TypeNumber, "返回已拉取事件批次中指定下标的指针 X 坐标"},
		{"tynel.app.poll_event_y", num1, TypeNumber, "返回已拉取事件批次中指定下标的指针 Y 坐标"},
		{"tynel.app.poll_event_delta_x", num1, TypeNumber, "返回已拉取事件批次中指定下标的滚动水平增量"},
		{"tynel.app.poll_event_delta_y", num1, TypeNumber, "返回已拉取事件批次中指定下标的滚动垂直增量"},
		{"tynel.app.poll_event_width", num1, TypeNumber, "返回已拉取事件批次中指定下标的窗口新宽度"},
		{"tynel.app.poll_event_height", num1, TypeNumber, "返回已拉取事件批次中指定下标的窗口新高度"},
		{"tynel.app.poll_event_scale", num1, TypeNumber, "返回已拉取事件批次中指定下标的 DPI 缩放因子"},
		{"tynel.app.poll_event_button", num1, TypeNumber, "返回已拉取事件批次中指定下标的鼠标按键编号"},
		{"tynel.app.poll_event_key_code", num1, TypeNumber, "返回已拉取事件批次中指定下标的按键扫描码"},
		{"tynel.app.poll_event_modifiers", num1, TypeNumber, "返回已拉取事件批次中指定下标的修饰键位掩码"},
		{"tynel.app.poll_event_text", num1, TypeString, "返回已拉取事件批次中指定下标的文本输入内容"},
		{"tynel.app.window_set_ime_rect", []int{TypeNumber, TypeNumber, TypeNumber, TypeNumber, TypeNumber}, TypeVoid, "更新指定窗口的原生 IME 候选框光标矩形（窗口逻辑坐标）"},
		{"tynel.app.poll_event_preedit_start", num1, TypeNumber, "返回已拉取 IME 预编辑事件中选区起始 UTF-16 下标"},
		{"tynel.app.poll_event_preedit_end", num1, TypeNumber, "返回已拉取 IME 预编辑事件中选区结束 UTF-16 下标"},
		{"tynel.app.clipboard_read_text", []int{}, TypeString, "从系统剪贴板读取纯文本"},
		{"tynel.app.clipboard_write_text", str1, TypeVoid, "向系统剪贴板写入纯文本"},
	}

	clockSpecs := []bindingSpec{
		// @tynel/time clock bindings (5; UTC calendar/ISO bindings in specBindings)
		{"tynel.time.monotonic_ms", []int{}, TypeNumber, "返回自进程启动以来的单调非递减毫秒浮点（带亚毫秒精度）"},
		{"tynel.time.monotonic_ns", []int{}, TypeNumber, "返回自进程启动以来的单调非递减纳秒数"},
		{"tynel.time.now_unix_ms", []int{}, TypeNumber, "返回当前 UTC 墙上时钟自 Unix 纪元起的毫秒时间戳"},
		{"tynel.time.now_unix_sec", []int{}, TypeNumber, "返回当前 UTC 墙上时钟自 Unix 纪元起的整秒时间戳"},
		{"tynel.time.sleep_ms", num1, TypeVoid, "同步休眠指定毫秒数（负数、NaN、无穷或越限按运行时数据错误退出 6）"},
	}

	const (
		parsedPathSpec  = "object{base:string,dir:string,ext:string,name:string,root:string}"
		fsStatusSpec    = "object{code:string,error:string,ok:bool}"
		fsStatSpec      = "object{isDir:bool,isFile:bool,size:number}"
		utcDateTimeSpec = "object{day:number,hour:number,millisecond:number,minute:number,month:number,second:number,weekday:number,year:number}"
		execOptionsSpec  = "object{args:array<string>,clearEnv:bool,cwd:string,env:array<string>,program:string,stdin:string,timeoutMs:number}"
		execResultSpec   = "object{errorMessage:string,exitCode:number,ok:bool,stderr:string,stdout:string,timedOut:bool}"
		cancelSourceSpec = "object{_cancelSourceBrand:string,_signal:promise<void>}"
		cancelTokenSpec  = "object{_cancelTokenBrand:string,_signal:promise<void>}"
		deferredSpec     = "object{_promise:promise<T>}"
		taskSpec         = "object{_promise:promise<T>,_signal:promise<void>,_taskBrand:string}"
		taskGroupSpec    = "object{_groupBrand:string,_id:number,_signal:promise<void>}"
		timerSpec        = "object{_id:number,_timerBrand:string}"
		tickerSpec       = "object{_id:number,_tickerBrand:string}"
		runtimeStatsSpec = "object{activeTasks:number,cpuCount:number,gcCount:number,heapAllocBytes:number,heapObjects:number}"
		channelSpec      = "object{_channelBrand:string,_id:number,_phantom:fn(T)=>T}"
		channelRecvSpec  = "object{closed:bool,ok:bool,value:optional<T>}"
		selectCaseSpec   = "object{_caseBrand:string,_id:number}"
		mutexSpec        = "object{_id:number,_mutexBrand:string}"
		rwMutexSpec      = "object{_id:number,_rwMutexBrand:string}"
		waitGroupSpec    = "object{_id:number,_waitGroupBrand:string}"
		onceSpec         = "object{_id:number,_onceBrand:string}"
		semaphoreSpec    = "object{_id:number,_semaphoreBrand:string}"
		condSpec         = "object{_condBrand:string,_id:number}"
		atomicIntSpec    = "object{_atomicIntBrand:string,_id:number}"
		atomicBoolSpec   = "object{_atomicBoolBrand:string,_id:number}"
		queryEntrySpec   = "object{key:string,value:string}"
		regexSpec        = "object{_pattern:string,_regexBrand:string}"
		regexMatchSpec   = "object{end:number,groups:array<string>,matched:bool,start:number,text:string}"
		tcpListenerSpec  = "object{_id:number,_tcpListenerBrand:string,addr:string}"
		tcpConnSpec      = "object{_id:number,_tcpConnBrand:string,localAddr:string,remoteAddr:string}"
		netStatusSpec      = "object{error:string,ok:bool}"
		netReadResultSpec  = "object{data:bytes,eof:bool,error:string,ok:bool}"
		httpHeaderSpec     = "object{name:string,value:string}"
		httpReqOptSpec     = "object{body:string,headers:array<" + httpHeaderSpec + ">,method:string,timeoutMs:number,url:string}"
		httpRespSpec       = "object{body:string,headers:array<" + httpHeaderSpec + ">,status:number,statusText:string}"
		httpSrvReqSpec     = "object{body:string,headers:array<" + httpHeaderSpec + ">,method:string,path:string,rawQuery:string}"
		httpSrvRespSpec    = "object{body:string,headers:array<" + httpHeaderSpec + ">,status:number}"
		httpServerSpec     = "object{_httpServerBrand:string,_id:number,addr:string}"
	)
	fsResultSpec := func(valSpec string) string {
		return "object{code:string,error:string,ok:bool,value:" + valSpec + "}"
	}
	timeResultSpec := func(valSpec string) string {
		return "object{error:string,ok:bool,value:" + valSpec + "}"
	}
	textResultSpec := func(valSpec string) string {
		return "object{error:string,ok:bool,value:" + valSpec + "}"
	}
	bytesResultSpec := func(valSpec string) string {
		return "object{error:string,ok:bool,value:" + valSpec + "}"
	}
	jsonResultSpec := func(valSpec string) string {
		return "object{column:number,errorMessage:string,line:number,offset:number,ok:bool,value:" + valSpec + "}"
	}
	ioResultSpec := func(valSpec string) string {
		return "object{eof:bool,error:string,ok:bool,value:" + valSpec + "}"
	}
	processResultSpec := func(valSpec string) string {
		return "object{error:string,ok:bool,value:" + valSpec + "}"
	}
	encodingResultSpec := func(valSpec string) string {
		return "object{error:string,ok:bool,value:" + valSpec + "}"
	}
	regexResultSpec := func(valSpec string) string {
		return "object{error:string,ok:bool,value:" + valSpec + "}"
	}
	netResultSpec := func(valSpec string) string {
		return "object{error:string,ok:bool,value:" + valSpec + "}"
	}

	specBindings := []struct {
		id         string
		typeParams []string
		params     []string
		result     string
		effect     Effect
		doc        string
	}{
		// @tynel/collections (17)
		{"tynel.collections.list_new", []string{"T"}, []string{}, "list<T>", EffectAlloc, "新建空的动态引用列表 List<T>"},
		{"tynel.collections.list_with_capacity", []string{"T"}, []string{"number"}, "list<T>", EffectAlloc, "按给定非负整数容量预分配空 List<T>（非法或越限退出 6）"},
		{"tynel.collections.list_from_array", []string{"T"}, []string{"array<T>"}, "list<T>", EffectAlloc, "复制同质数组元素构造独立存储的 List<T>"},
		{"tynel.collections.list_len", []string{"T"}, []string{"list<T>"}, "number", EffectRead, "返回 List<T> 当前元素个数"},
		{"tynel.collections.list_cap", []string{"T"}, []string{"list<T>"}, "number", EffectRead, "返回 List<T> 当前底层容量"},
		{"tynel.collections.list_get", []string{"T"}, []string{"list<T>", "number"}, "T", EffectRead, "读取 List<T> 指定下标元素（越界或非整数退出 6）"},
		{"tynel.collections.list_set", []string{"T"}, []string{"list<T>", "number", "T"}, "void", EffectMutate, "原地覆盖 List<T> 指定下标元素（越界或非整数退出 6）"},
		{"tynel.collections.list_push", []string{"T"}, []string{"list<T>", "T"}, "number", EffectMutate, "向 List<T> 尾部追加元素（按需倍增扩容）并返回新长度"},
		{"tynel.collections.list_pop", []string{"T"}, []string{"list<T>"}, "T", EffectMutate, "弹出并返回 List<T> 末尾元素且清空空位指针（空列表退出 6）"},
		{"tynel.collections.list_clear", []string{"T"}, []string{"list<T>"}, "void", EffectMutate, "清空 List<T> 全部元素并置零槽位引用以释放 GC 持有（保留容量）"},
		{"tynel.collections.list_to_array", []string{"T"}, []string{"list<T>"}, "array<T>", EffectAlloc, "复制 List<T> 当前元素为独立 T[] 数组快照"},
		{"tynel.collections.list_reverse", []string{"T"}, []string{"list<T>"}, "void", EffectMutate, "原地反转 List<T> 中的元素顺序"},
		{"tynel.collections.list_slice", []string{"T"}, []string{"list<T>", "number", "number"}, "list<T>", EffectAlloc, "按 ECMA-262 slice 规则复制 List<T> 子区间为独立 List<T>"},
		{"tynel.collections.list_extend", []string{"T"}, []string{"list<T>", "array<T>"}, "number", EffectMutate, "将数组元素依次追加到 List<T> 末尾并返回新长度"},
		{"tynel.collections.list_sort", []string{"T"}, []string{"list<T>", "fn(T,T)=>number"}, "void", EffectMutate, "按比较回调原地稳定排序 List<T>（cmp(a, b) < 0 为前，NaN 视作相等）"},
		{"tynel.collections.map_new", []string{"K", "V"}, []string{}, "map<K,V>", EffectAlloc, "新建空的插入有序键值映射 Map<K, V>"},
		{"tynel.collections.map_set", []string{"K", "V"}, []string{"map<K,V>", "K", "V"}, "void", EffectMutate, "按 SameValueZero 写入或更新 Map<K, V> 键值（更新不改变插入序）"},
		{"tynel.collections.map_get", []string{"K", "V"}, []string{"map<K,V>", "K"}, "optional<V>", EffectRead, "按 SameValueZero 查询 Map<K, V>，未命中返回 undefined"},
		{"tynel.collections.map_has", []string{"K", "V"}, []string{"map<K,V>", "K"}, "bool", EffectRead, "按 SameValueZero 判定 Map<K, V> 是否包含指定键"},
		{"tynel.collections.map_delete", []string{"K", "V"}, []string{"map<K,V>", "K"}, "bool", EffectMutate, "按 SameValueZero 删除指定键并释放槽位引用，返回是否存在该键"},
		{"tynel.collections.map_size", []string{"K", "V"}, []string{"map<K,V>"}, "number", EffectRead, "返回 Map<K, V> 当前键值对数量"},
		{"tynel.collections.map_clear", []string{"K", "V"}, []string{"map<K,V>"}, "void", EffectMutate, "清空 Map<K, V> 全部键值并释放槽位引用"},
		{"tynel.collections.map_keys", []string{"K", "V"}, []string{"map<K,V>"}, "array<K>", EffectAlloc, "按插入顺序返回 Map<K, V> 全部键的独立数组快照"},
		{"tynel.collections.map_values", []string{"K", "V"}, []string{"map<K,V>"}, "array<V>", EffectAlloc, "按插入顺序返回 Map<K, V> 全部值的独立数组快照"},
		{"tynel.collections.set_new", []string{"T"}, []string{}, "set<T>", EffectAlloc, "新建空的插入有序去重集合 Set<T>"},
		{"tynel.collections.set_add", []string{"T"}, []string{"set<T>", "T"}, "bool", EffectMutate, "按 SameValueZero 向 Set<T> 插入元素，首次插入返回 true"},
		{"tynel.collections.set_has", []string{"T"}, []string{"set<T>", "T"}, "bool", EffectRead, "按 SameValueZero 判定 Set<T> 是否包含指定元素"},
		{"tynel.collections.set_delete", []string{"T"}, []string{"set<T>", "T"}, "bool", EffectMutate, "按 SameValueZero 从 Set<T> 删除元素并释放槽位引用，返回是否存在"},
		{"tynel.collections.set_size", []string{"T"}, []string{"set<T>"}, "number", EffectRead, "返回 Set<T> 当前元素数量"},
		{"tynel.collections.set_clear", []string{"T"}, []string{"set<T>"}, "void", EffectMutate, "清空 Set<T> 全部元素并释放槽位引用"},
		{"tynel.collections.set_values", []string{"T"}, []string{"set<T>"}, "array<T>", EffectAlloc, "按插入顺序返回 Set<T> 全部元素的独立数组快照"},
		{"tynel.collections.array_filled", []string{"T"}, []string{"number", "T"}, "array<T>", EffectPure, "分配长度为 count 并逐槽填入 value 的新 T[] 数组（非法长度退出 6）"},
		{"tynel.collections.array_range", nil, []string{"number", "number"}, "array<number>", EffectPure, "构造 [start, end) 整数递增数组（非整数或跨度越限退出 6）"},
		{"tynel.collections.array_append", []string{"T"}, []string{"array<T>", "T"}, "array<T>", EffectPure, "分配并复制新 T[] 在末尾追加元素（不共享原底层数组）"},
		{"tynel.collections.array_concat", []string{"T"}, []string{"array<T>", "array<T>"}, "array<T>", EffectPure, "拼接两段同质数组为新分配的 T[]"},
		{"tynel.collections.array_slice", []string{"T"}, []string{"array<T>", "number", "number"}, "array<T>", EffectPure, "按 ECMA-262 slice 规则复制 T[] 子区间为独立数组（不共享底层存储）"},
		{"tynel.collections.array_slice_from", []string{"T"}, []string{"array<T>", "number"}, "array<T>", EffectPure, "按 ECMA-262 slice 规则从 start 复制到末尾为独立 T[]"},
		{"tynel.collections.array_sort", []string{"T"}, []string{"array<T>", "fn(T,T)=>number"}, "array<T>", EffectAlloc, "按比较回调复制并稳定排序 T[]，返回新数组副本（不修改原数组）"},

		// @tynel/path composite bindings (3)
		{"tynel.path.join_all", nil, []string{"array<string>"}, "string", EffectPure, "按 POSIX 规则拼接并规范化多段路径数组"},
		{"tynel.path.parse", nil, []string{"string"}, parsedPathSpec, EffectPure, "按 POSIX 规则拆解路径为 { root, dir, base, ext, name }"},
		{"tynel.path.format", nil, []string{parsedPathSpec}, "string", EffectPure, "按 POSIX 规则把 ParsedPath 还原为路径字符串"},

		// @tynel/bytes (22)
		{"tynel.bytes.bytes_append", nil, []string{"bytes", "number"}, "number", EffectMutate, "向 Bytes 缓冲末尾追加单个字节 [0, 255] 并返回新长度（非法字节或越限退出 6）"},
		{"tynel.bytes.bytes_concat", nil, []string{"bytes", "bytes"}, "bytes", EffectAlloc, "拼接两段 Bytes 缓冲为独立新分配的 Bytes"},
		{"tynel.bytes.bytes_ensure_capacity", nil, []string{"bytes", "number"}, "void", EffectMutate, "原地确保 Bytes 缓冲底层容量至少为 capacity（保留已有字节，非法或越限退出 6）"},
		{"tynel.bytes.bytes_equal", nil, []string{"bytes", "bytes"}, "bool", EffectRead, "按内容逐字节比较两段 Bytes 是否相等"},
		{"tynel.bytes.bytes_from_hex", nil, []string{"string"}, bytesResultSpec("bytes"), EffectAlloc, "严格解析偶数长度十六进制字符串为 Bytes，失败返回 ok=false"},
		{"tynel.bytes.bytes_from_utf8", nil, []string{"string"}, "bytes", EffectAlloc, "将 UTF-16 字符串编码为 UTF-8 字节缓冲 Bytes"},
		{"tynel.bytes.bytes_get", nil, []string{"bytes", "number"}, "number", EffectRead, "读取 Bytes 指定偏移处的无符号字节值 [0, 255]（越界或非整数退出 6）"},
		{"tynel.bytes.bytes_len", nil, []string{"bytes"}, "number", EffectRead, "返回 Bytes 当前字节长度"},
		{"tynel.bytes.bytes_new", nil, []string{"number"}, "bytes", EffectAlloc, "分配指定长度的零填充 Bytes 缓冲（负数、非整数或超过 64 MiB 退出 6）"},
		{"tynel.bytes.bytes_read_f32_le", nil, []string{"bytes", "number"}, "number", EffectRead, "从指定字节偏移按小端序读取 IEEE 754 32 位浮点数（越界或非整数退出 6）"},
		{"tynel.bytes.bytes_read_u16_le", nil, []string{"bytes", "number"}, "number", EffectRead, "从指定字节偏移按小端序读取无符号 16 位整数（越界或非整数退出 6）"},
		{"tynel.bytes.bytes_read_u32_be", nil, []string{"bytes", "number"}, "number", EffectRead, "从指定字节偏移按大端序读取无符号 32 位整数（越界或非整数退出 6）"},
		{"tynel.bytes.bytes_read_u32_le", nil, []string{"bytes", "number"}, "number", EffectRead, "从指定字节偏移按小端序读取无符号 32 位整数（越界或非整数退出 6）"},
		{"tynel.bytes.bytes_reset", nil, []string{"bytes"}, "void", EffectMutate, "原地将 Bytes 缓冲长度清零并保留底层容量以支持零分配复用"},
		{"tynel.bytes.bytes_set", nil, []string{"bytes", "number", "number"}, "void", EffectMutate, "原地写入 Bytes 指定偏移处的无符号字节值 [0, 255]（越界或非法值退出 6）"},
		{"tynel.bytes.bytes_slice", nil, []string{"bytes", "number", "number"}, "bytes", EffectAlloc, "按 ECMA-262 slice 规则复制 Bytes 子区间为独立新缓冲"},
		{"tynel.bytes.bytes_to_hex", nil, []string{"bytes"}, "string", EffectRead, "将 Bytes 编码为小写十六进制字符串"},
		{"tynel.bytes.bytes_to_utf8", nil, []string{"bytes"}, bytesResultSpec("string"), EffectRead, "严格校验 UTF-8 并将 Bytes 解码为字符串，非法 UTF-8 返回 ok=false"},
		{"tynel.bytes.bytes_write_f32_le", nil, []string{"bytes", "number", "number"}, "void", EffectMutate, "向指定字节偏移按小端序写入 IEEE 754 32 位浮点数（越界或非整数偏移退出 6）"},
		{"tynel.bytes.bytes_write_u16_le", nil, []string{"bytes", "number", "number"}, "void", EffectMutate, "向指定字节偏移按小端序写入无符号 16 位整数（越界或非法值退出 6）"},
		{"tynel.bytes.bytes_write_u32_be", nil, []string{"bytes", "number", "number"}, "void", EffectMutate, "向指定字节偏移按大端序写入无符号 32 位整数（越界或非法值退出 6）"},
		{"tynel.bytes.bytes_write_u32_le", nil, []string{"bytes", "number", "number"}, "void", EffectMutate, "向指定字节偏移按小端序写入无符号 32 位整数（越界或非法值退出 6）"},

		// @tynel/crypto (3)
		{"tynel.crypto.sha256_bytes", nil, []string{"bytes"}, "bytes", EffectAlloc, "计算 Bytes 的 SHA-256 摘要并返回 32 字节 Bytes"},
		{"tynel.crypto.sha256_hex", nil, []string{"bytes"}, "string", EffectRead, "计算 Bytes 的 SHA-256 摘要并返回 64 字符小写十六进制串"},
		{"tynel.crypto.sha256_string_hex", nil, []string{"string"}, "string", EffectPure, "计算 UTF-8 编码字符串的 SHA-256 摘要并返回 64 字符小写十六进制串"},

		// @tynel/fs (18)
		{"tynel.fs.append_text_file", nil, []string{"string", "string"}, fsStatusSpec, EffectIO, "向 UTF-8 文本文件末尾追加内容，返回显式 FsStatus（不抛异常）"},
		{"tynel.fs.copy_file", nil, []string{"string", "string"}, fsStatusSpec, EffectIO, "在确认源文件可读后复制文件到目标路径，返回显式 FsStatus"},
		{"tynel.fs.cwd", nil, []string{}, fsResultSpec("string"), EffectProcess, "读取进程当前工作目录，返回 FsResult<string>"},
		{"tynel.fs.exists", nil, []string{"string"}, fsResultSpec("bool"), EffectIO, "检查路径是否存在（区分不存在 false 与权限/路径错误 ok=false）"},
		{"tynel.fs.make_temp_dir", nil, []string{"string", "string"}, fsResultSpec("string"), EffectIO, "在指定目录（空串表示系统临时目录）创建唯一临时目录，返回 FsResult<string>"},
		{"tynel.fs.mkdir", nil, []string{"string"}, fsStatusSpec, EffectIO, "创建单层目录，返回显式 FsStatus"},
		{"tynel.fs.mkdir_all", nil, []string{"string"}, fsStatusSpec, EffectIO, "递归创建目录层级，返回显式 FsStatus"},
		{"tynel.fs.read_bytes_file", nil, []string{"string"}, fsResultSpec("bytes"), EffectIO, "以原始二进制方式读取文件（上限 64 MiB），返回 FsResult<Bytes>"},
		{"tynel.fs.read_dir", nil, []string{"string"}, fsResultSpec("array<string>"), EffectIO, "读取目录直接子项名称（按字典序排序），返回 FsResult<string[]>"},
		{"tynel.fs.read_text_file", nil, []string{"string"}, fsResultSpec("string"), EffectIO, "读取 UTF-8 文本文件（上限 64 MiB），返回 FsResult<string>"},
		{"tynel.fs.realpath", nil, []string{"string"}, fsResultSpec("string"), EffectIO, "解析路径中的符号链接并返回规范化绝对路径，返回 FsResult<string>"},
		{"tynel.fs.remove", nil, []string{"string"}, fsStatusSpec, EffectIO, "删除单个文件或空目录，返回显式 FsStatus"},
		{"tynel.fs.remove_all", nil, []string{"string"}, fsStatusSpec, EffectIO, "递归删除文件或目录，返回显式 FsStatus（空路径报 EINVAL）"},
		{"tynel.fs.rename", nil, []string{"string", "string"}, fsStatusSpec, EffectIO, "移动或重命名文件/目录，返回显式 FsStatus"},
		{"tynel.fs.stat", nil, []string{"string"}, fsResultSpec(fsStatSpec), EffectIO, "读取文件或目录基础元数据，返回 FsResult<FsStat>"},
		{"tynel.fs.symlink_target", nil, []string{"string"}, fsResultSpec("string"), EffectIO, "读取符号链接的原始目标路径，返回 FsResult<string>"},
		{"tynel.fs.write_bytes_file", nil, []string{"string", "bytes"}, fsStatusSpec, EffectIO, "以原始二进制方式覆写文件（按需创建），返回显式 FsStatus"},
		{"tynel.fs.write_text_file", nil, []string{"string", "string"}, fsStatusSpec, EffectIO, "以 UTF-8 覆写文本文件（按需创建），返回显式 FsStatus"},

		// @tynel/text composite, TextResult & StringBuilder bindings (14)
		{"tynel.text.join", nil, []string{"array<string>", "string"}, "string", EffectPure, "按 UTF-16 code unit 精确拼接字符串数组"},
		{"tynel.text.parse_int_radix", nil, []string{"string", "number"}, textResultSpec("number"), EffectPure, "按 [2, 36] 进制严格解析安全整数字符串，失败返回 ok=false"},
		{"tynel.text.parse_number", nil, []string{"string"}, textResultSpec("number"), EffectPure, "严格解析十进制/科学计数法数字或 ±Infinity，失败返回 ok=false"},
		{"tynel.text.sb_append", nil, []string{"stringBuilder", "string"}, "void", EffectMutate, "向 StringBuilder 末尾追加 UTF-16 字符串内容"},
		{"tynel.text.sb_append_char", nil, []string{"stringBuilder", "number"}, "void", EffectMutate, "按 ECMA-262 ToUint16 向 StringBuilder 追加单个 UTF-16 码元"},
		{"tynel.text.sb_clear", nil, []string{"stringBuilder"}, "void", EffectMutate, "清空 StringBuilder 缓冲区内容（保留底层容量）"},
		{"tynel.text.sb_len", nil, []string{"stringBuilder"}, "number", EffectRead, "返回 StringBuilder 当前缓冲的 UTF-16 码元个数"},
		{"tynel.text.sb_new", nil, []string{}, "stringBuilder", EffectAlloc, "新建空的可变字符串构造器 StringBuilder"},
		{"tynel.text.sb_to_string", nil, []string{"stringBuilder"}, "string", EffectRead, "将 StringBuilder 当前内容复制为独立不可变字符串"},
		{"tynel.text.sb_with_capacity", nil, []string{"number"}, "stringBuilder", EffectAlloc, "按非负整数容量预分配空 StringBuilder（非法或越限退出 6）"},
		{"tynel.text.split", nil, []string{"string", "string"}, "array<string>", EffectPure, "按字面分隔符拆分字符串（空分隔符按 UTF-16 码元逐个拆分）"},
		{"tynel.text.split_n", nil, []string{"string", "string", "number"}, "array<string>", EffectPure, "按字面分隔符最多拆分为 limit 段（负数或非整数退出 6）"},
		{"tynel.text.utf16_offset_to_utf8", nil, []string{"string", "number"}, textResultSpec("number"), EffectPure, "将 UTF-16 码元偏移映射为 UTF-8 字节偏移（禁止切分代理对）"},
		{"tynel.text.utf8_offset_to_utf16", nil, []string{"string", "number"}, textResultSpec("number"), EffectPure, "将 UTF-8 字节偏移映射为 UTF-16 码元偏移（禁止切分多字节序列）"},

		// @tynel/time pure UTC calendar & ISO-8601 bindings (4)
		{"tynel.time.format_utc_iso", nil, []string{"number"}, timeResultSpec("string"), EffectPure, "将 [0000..9999] 年范围内的 Unix 毫秒时间戳格式化为 RFC 3339 / ISO-8601 UTC 字符串"},
		{"tynel.time.from_utc_date_time", nil, []string{utcDateTimeSpec}, timeResultSpec("number"), EffectPure, "严格校验公历 UTC 日期时间分量（忽略 weekday）并转换为 Unix 毫秒时间戳"},
		{"tynel.time.parse_utc_iso", nil, []string{"string"}, timeResultSpec("number"), EffectPure, "严格解析 RFC 3339 / ISO-8601 字符串（含 Z 或 ±HH:MM 偏移）为 Unix 毫秒时间戳"},
		{"tynel.time.to_utc_date_time", nil, []string{"number"}, timeResultSpec(utcDateTimeSpec), EffectPure, "将 [0000..9999] 年范围内的 Unix 毫秒时间戳分解为 UtcDateTime（越界返回 ok=false）"},

		// @tynel/json (9)
		{"tynel.json.array", nil, []string{"list<jsonValue>"}, "jsonValue", EffectAlloc, "用 List<JsonValue> 构造 JsonArray 判别联合值"},
		{"tynel.json.bool", nil, []string{"bool"}, "jsonValue", EffectAlloc, "构造 JsonBool 判别联合值"},
		{"tynel.json.null", nil, []string{}, "jsonValue", EffectAlloc, "构造 JsonNull 判别联合值"},
		{"tynel.json.number", nil, []string{"number"}, "jsonValue", EffectAlloc, "构造 JsonNumber 判别联合值"},
		{"tynel.json.object", nil, []string{"map<string,jsonValue>"}, "jsonValue", EffectAlloc, "用 Map<string, JsonValue> 构造 JsonObject 判别联合值"},
		{"tynel.json.parse", nil, []string{"string"}, jsonResultSpec("jsonValue"), EffectAlloc, "按 RFC 8259 严格解析 JSON 字符串为 JsonValue（失败返回带精确偏移与行列的 JsonResult）"},
		{"tynel.json.string", nil, []string{"string"}, "jsonValue", EffectAlloc, "构造 JsonString 判别联合值"},
		{"tynel.json.stringify", nil, []string{"jsonValue"}, jsonResultSpec("string"), EffectRead, "将 JsonValue 确定性序列化为紧凑 JSON（对象键按字典序，不转义 <>&，NaN/Infinity/超深返回 ok=false）"},
		{"tynel.json.stringify_pretty", nil, []string{"jsonValue", "number"}, jsonResultSpec("string"), EffectRead, "将 JsonValue 按缩进空格数 [0, 16] 确定性格式化为缩进 JSON（对象键按字典序，失败返回 ok=false）"},

		// @tynel/io stdin bindings (3)
		{"tynel.io.read_stdin_all", nil, []string{}, ioResultSpec("string"), EffectIO, "读取标准输入剩余全部字节并按 UTF-8 解码，返回 IoResult<string>"},
		{"tynel.io.read_stdin_line", nil, []string{}, ioResultSpec("string"), EffectIO, "按行读取标准输入（去除行尾 \r\n 或 \n），EOF 时返回 eof=true 的 IoResult<string>"},
		{"tynel.io.read_stdin_bytes", nil, []string{}, ioResultSpec("bytes"), EffectIO, "读取标准输入剩余全部原始字节，返回 IoResult<Bytes>"},

		// @tynel/process extended bindings (5)
		{"tynel.process.args", nil, []string{}, "array<string>", EffectProcess, "返回用户命令行参数数组的新副本（不含 argv[0]）"},
		{"tynel.process.get_env", nil, []string{"string"}, "optional<string>", EffectProcess, "读取指定名称的环境变量；未设置返回 undefined，空值返回空串"},
		{"tynel.process.env_keys", nil, []string{}, "array<string>", EffectProcess, "返回当前进程环境变量键名的去重字典序数组"},
		{"tynel.process.cwd", nil, []string{}, processResultSpec("string"), EffectProcess, "读取当前进程工作目录，返回 ProcessResult<string>"},
		{"tynel.process.exec", nil, []string{execOptionsSpec}, execResultSpec, EffectProcess, "以受控参数、工作目录、环境与超时同步执行子进程，返回扁平 ExecResult"},

		// @tynel/async (27)
		{"tynel.async.cancel_source_cancel", nil, []string{cancelSourceSpec, "string"}, "void", EffectMutate, "幂等触发取消源，以 AbortError 与指定原因拒绝内部取消信号"},
		{"tynel.async.cancel_source_new", nil, []string{}, cancelSourceSpec, EffectAlloc, "创建新的未取消 CancellationSource"},
		{"tynel.async.cancel_source_token", nil, []string{cancelSourceSpec}, cancelTokenSpec, EffectAlloc, "从 CancellationSource 派生只读 CancellationToken"},
		{"tynel.async.cancel_token_is_cancelled", nil, []string{cancelTokenSpec}, "bool", EffectRead, "非阻塞查询 CancellationToken 是否已取消"},
		{"tynel.async.cancel_token_reason", nil, []string{cancelTokenSpec}, "optional<string>", EffectRead, "若已取消返回取消原因文本，否则返回 undefined"},
		{"tynel.async.cancel_token_throw_if_cancelled", nil, []string{cancelTokenSpec}, "void", EffectRead, "若 CancellationToken 已取消则立即抛出 AbortError"},
		{"tynel.async.deferred_new", []string{"T"}, []string{}, deferredSpec, EffectAlloc, "创建新的 pending 状态 Deferred<T>"},
		{"tynel.async.deferred_promise", []string{"T"}, []string{deferredSpec}, "promise<T>", EffectRead, "返回 Deferred<T> 关联的 Promise<T>"},
		{"tynel.async.deferred_reject", []string{"T"}, []string{deferredSpec, "error"}, "void", EffectMutate, "幂等以受控 Error 拒绝 Deferred<T>"},
		{"tynel.async.deferred_resolve", []string{"T"}, []string{deferredSpec, "T"}, "void", EffectMutate, "幂等以成功值落定 Deferred<T>"},
		{"tynel.async.map_concurrent", []string{"T", "R"}, []string{"array<T>", "number", "fn(T)=>promise<R>"}, "promise<array<R>>", EffectAlloc, "以最大并发度 limit 并发执行 fn(item) 并保序返回 Promise<R[]>"},
		{"tynel.async.sleep", nil, []string{"number"}, "promise<void>", EffectClock, "异步非阻塞休眠指定毫秒数（非法时长以 RangeError 拒绝）"},
		{"tynel.async.sleep_cancellable", nil, []string{"number", cancelTokenSpec}, "promise<void>", EffectClock, "支持取消令牌的异步非阻塞休眠（取消时以 AbortError 提前拒绝）"},
		{"tynel.async.task_await", []string{"T"}, []string{taskSpec}, "promise<T>", EffectRead, "等待 Task<T> 落定并返回结果 Promise<T>"},
		{"tynel.async.task_cancel", []string{"T"}, []string{taskSpec, "string"}, "void", EffectMutate, "幂等取消 Task<T> 的内部取消令牌"},
		{"tynel.async.task_group_cancel", nil, []string{taskGroupSpec, "string"}, "void", EffectMutate, "幂等取消 TaskGroup 共享取消令牌并传播至全部子任务"},
		{"tynel.async.task_group_new", nil, []string{"number"}, taskGroupSpec, EffectAlloc, "创建结构化并发 TaskGroup（limit=0 不限并发，>0 为最大并发度）"},
		{"tynel.async.task_group_spawn", nil, []string{taskGroupSpec, "fn(" + cancelTokenSpec + ")=>promise<void>"}, "void", EffectMutate, "在 TaskGroup 内派发结构化子任务，任一失败触发 fail-fast 取消"},
		{"tynel.async.task_group_token", nil, []string{taskGroupSpec}, cancelTokenSpec, EffectAlloc, "获取 TaskGroup 共享的只读 CancellationToken"},
		{"tynel.async.task_group_wait", nil, []string{taskGroupSpec}, "promise<void>", EffectMutate, "关闭 TaskGroup、等待全部子任务干净收尾并传播首个失败错误"},
		{"tynel.async.task_group_with_token", nil, []string{"number", cancelTokenSpec}, taskGroupSpec, EffectAlloc, "创建关联父取消令牌的结构化并发 TaskGroup"},
		{"tynel.async.task_is_cancelled", []string{"T"}, []string{taskSpec}, "bool", EffectRead, "非阻塞查询 Task<T> 是否已被取消"},
		{"tynel.async.task_is_done", []string{"T"}, []string{taskSpec}, "bool", EffectRead, "非阻塞查询 Task<T> 是否已落定完成"},
		{"tynel.async.task_spawn", []string{"T"}, []string{"fn(" + cancelTokenSpec + ")=>promise<T>"}, taskSpec, EffectAlloc, "立即启动独立可取消异步任务并返回 Task<T> 句柄"},
		{"tynel.async.task_spawn_with_token", []string{"T"}, []string{cancelTokenSpec, "fn(" + cancelTokenSpec + ")=>promise<T>"}, taskSpec, EffectAlloc, "立即启动关联父取消令牌的独立异步任务并返回 Task<T> 句柄"},
		{"tynel.async.with_timeout", []string{"T"}, []string{"promise<T>", "number"}, "promise<T>", EffectClock, "为 Promise<T> 附加毫秒超时上限，超时以 Error(timeout) 拒绝"},
		{"tynel.async.runtime_gc", nil, []string{}, "void", EffectMutate, "触发一次受控垃圾回收周期"},
		{"tynel.async.runtime_stats", nil, []string{}, runtimeStatsSpec, EffectRead, "返回当前运行时的活跃任务数、逻辑 CPU 数、GC 次数与堆内存统计"},
		{"tynel.async.ticker_destroy", nil, []string{tickerSpec}, "void", EffectMutate, "幂等停止并销毁 Ticker 句柄以释放运行时注册表引用"},
		{"tynel.async.ticker_new", nil, []string{"number"}, tickerSpec, EffectClock, "创建以正毫秒周期触发的异步周期触发器 Ticker"},
		{"tynel.async.ticker_next", nil, []string{tickerSpec}, "promise<bool>", EffectClock, "异步等待下一次 Ticker 周期触发（返回 true）或停止信号（返回 false）"},
		{"tynel.async.ticker_stop", nil, []string{tickerSpec}, "void", EffectMutate, "幂等停止 Ticker 并唤醒等待者，保证零泄漏"},
		{"tynel.async.timer_destroy", nil, []string{timerSpec}, "void", EffectMutate, "幂等停止并销毁 Timer 句柄以释放运行时注册表引用"},
		{"tynel.async.timer_new", nil, []string{"number"}, timerSpec, EffectClock, "创建可停止、可重置的一次性异步定时器 Timer"},
		{"tynel.async.timer_reset", nil, []string{timerSpec, "number"}, "bool", EffectClock, "将 Timer 重置为指定毫秒数，返回重置前是否处于活动状态"},
		{"tynel.async.timer_stop", nil, []string{timerSpec}, "bool", EffectMutate, "停止 Timer 并唤醒等待者返回 false，返回停止前是否处于活动状态"},
		{"tynel.async.timer_wait", nil, []string{timerSpec}, "promise<bool>", EffectClock, "异步等待 Timer 触发（返回 true）或被停止（返回 false）"},
		{"tynel.async.yield_now", nil, []string{}, "promise<void>", EffectClock, "主动让出调度时间片一次并落定为 Promise<void>"},

		// @tynel/encoding (14)
		{"tynel.encoding.base64_decode", nil, []string{"string"}, encodingResultSpec("bytes"), EffectAlloc, "严格解码 RFC 4648 标准 Base64 字符串为 Bytes"},
		{"tynel.encoding.base64_encode", nil, []string{"bytes"}, "string", EffectRead, "按 RFC 4648 标准 Base64（含 = 填充）编码 Bytes"},
		{"tynel.encoding.base64_url_decode", nil, []string{"string"}, encodingResultSpec("bytes"), EffectAlloc, "严格解码 RFC 4648 URL-safe Base64（兼容带填充或无填充）为 Bytes"},
		{"tynel.encoding.base64_url_encode", nil, []string{"bytes"}, "string", EffectRead, "按 RFC 4648 URL-safe 无填充 Base64 编码 Bytes"},
		{"tynel.encoding.hex_decode", nil, []string{"string"}, encodingResultSpec("bytes"), EffectAlloc, "严格解码偶数长度十六进制字符串为 Bytes"},
		{"tynel.encoding.hex_encode", nil, []string{"bytes"}, "string", EffectRead, "将 Bytes 编码为小写十六进制字符串"},
		{"tynel.encoding.query_parse", nil, []string{"string"}, encodingResultSpec("array<" + queryEntrySpec + ">"), EffectAlloc, "解析 URL 查询串（跳过可选 ?）并保序返回 QueryEntry[]"},
		{"tynel.encoding.query_stringify", nil, []string{"array<" + queryEntrySpec + ">"}, "string", EffectPure, "将 QueryEntry[] 按出现顺序编码为 application/x-www-form-urlencoded 查询串"},
		{"tynel.encoding.url_decode_component", nil, []string{"string"}, encodingResultSpec("string"), EffectPure, "严格解码 RFC 3986 percent-encoding（不把 + 转为空格）"},
		{"tynel.encoding.url_decode_query", nil, []string{"string"}, encodingResultSpec("string"), EffectPure, "按 application/x-www-form-urlencoded 严格解码查询参数分量"},
		{"tynel.encoding.url_encode_component", nil, []string{"string"}, "string", EffectPure, "按 RFC 3986 percent-encoding 编码（保留 A-Za-z0-9-_.~）"},
		{"tynel.encoding.url_encode_query", nil, []string{"string"}, "string", EffectPure, "按 application/x-www-form-urlencoded 编码查询参数分量"},
		{"tynel.encoding.utf8_decode", nil, []string{"bytes"}, encodingResultSpec("string"), EffectRead, "严格校验 UTF-8 并将 Bytes 解码为字符串"},
		{"tynel.encoding.utf8_encode", nil, []string{"string"}, "bytes", EffectAlloc, "将 UTF-16 字符串编码为 UTF-8 字节缓冲 Bytes"},

		// @tynel/regex (10)
		{"tynel.regex.compile", nil, []string{"string"}, regexResultSpec(regexSpec), EffectPure, "按 RE2 线性时间语法编译正则表达式，非法语法返回 ok=false"},
		{"tynel.regex.compile_with_flags", nil, []string{"string", "string"}, regexResultSpec(regexSpec), EffectPure, "按 RE2 语法与标准标志（i/m/s）编译正则表达式"},
		{"tynel.regex.escape", nil, []string{"string"}, "string", EffectPure, "转义字面量中的所有正则元字符"},
		{"tynel.regex.find", nil, []string{regexSpec, "string"}, regexMatchSpec, EffectPure, "返回首个匹配及捕获组（UTF-16 码元偏移）"},
		{"tynel.regex.find_all", nil, []string{regexSpec, "string", "number"}, "array<" + regexMatchSpec + ">", EffectAlloc, "返回最多 limit 个非重叠匹配（limit < 0 表示全部）"},
		{"tynel.regex.pattern", nil, []string{regexSpec}, "string", EffectPure, "返回已编译正则的规范模式字符串"},
		{"tynel.regex.replace", nil, []string{regexSpec, "string", "string"}, "string", EffectPure, "仅替换首个匹配（支持 $1/${1}/$$ 捕获组展开）"},
		{"tynel.regex.replace_all", nil, []string{regexSpec, "string", "string"}, "string", EffectPure, "替换全部非重叠匹配（支持 $1/${1}/$$ 捕获组展开）"},
		{"tynel.regex.split", nil, []string{regexSpec, "string", "number"}, "array<string>", EffectAlloc, "按正则拆分输入字符串（limit <= 0 返回全部）"},
		{"tynel.regex.test", nil, []string{regexSpec, "string"}, "bool", EffectPure, "判定输入字符串中是否存在匹配"},

		// @tynel/net core (9)
		{"tynel.net.dns_lookup", nil, []string{"string"}, "promise<" + netResultSpec("array<string>") + ">", EffectIO, "异步解析主机名为 IP 地址数组"},
		{"tynel.net.tcp_accept", nil, []string{tcpListenerSpec}, "promise<" + netResultSpec(tcpConnSpec) + ">", EffectIO, "异步接受入站 TCP 连接"},
		{"tynel.net.tcp_close", nil, []string{tcpConnSpec}, "promise<" + netStatusSpec + ">", EffectIO, "异步幂等关闭 TCP/TLS 连接并释放句柄"},
		{"tynel.net.tcp_connect", nil, []string{"string", "number"}, "promise<" + netResultSpec(tcpConnSpec) + ">", EffectIO, "异步建立出站 TCP 连接"},
		{"tynel.net.tcp_listen", nil, []string{"string"}, "promise<" + netResultSpec(tcpListenerSpec) + ">", EffectIO, "异步监听指定 TCP 地址"},
		{"tynel.net.tcp_listener_close", nil, []string{tcpListenerSpec}, "promise<" + netStatusSpec + ">", EffectIO, "异步幂等关闭 TCP 监听器并释放句柄"},
		{"tynel.net.tcp_read", nil, []string{tcpConnSpec, "number"}, "promise<" + netReadResultSpec + ">", EffectIO, "异步从连接读取最多 maxBytes 字节"},
		{"tynel.net.tcp_write", nil, []string{tcpConnSpec, "bytes"}, "promise<" + netResultSpec("number") + ">", EffectIO, "异步向连接写入全部字节并返回写入长度"},
		{"tynel.net.tls_connect", nil, []string{"string", "string", "bool", "number"}, "promise<" + netResultSpec(tcpConnSpec) + ">", EffectIO, "异步建立出站 TLS 连接并返回统一连接句柄"},

		// @tynel/net HTTP (5)
		{"tynel.net.http_fetch", nil, []string{httpReqOptSpec}, "promise<" + netResultSpec(httpRespSpec) + ">", EffectIO, "异步发送自定义 HTTP 请求并返回完整响应"},
		{"tynel.net.http_get", nil, []string{"string", "number"}, "promise<" + netResultSpec(httpRespSpec) + ">", EffectIO, "异步发送 HTTP GET 请求"},
		{"tynel.net.http_post", nil, []string{"string", "string", "string", "number"}, "promise<" + netResultSpec(httpRespSpec) + ">", EffectIO, "异步发送 HTTP POST 请求"},
		{"tynel.net.http_serve", nil, []string{"string", "fn(" + httpSrvReqSpec + ")=>promise<" + httpSrvRespSpec + ">"}, "promise<" + netResultSpec(httpServerSpec) + ">", EffectIO, "启动异步 HTTP Server 并并发调度异步处理器"},
		{"tynel.net.http_server_close", nil, []string{httpServerSpec}, "promise<" + netStatusSpec + ">", EffectIO, "异步优雅关闭 HTTP Server 并释放句柄"},

		// @tynel/sync Channel<T>, Select, Synchronization & Atomic Primitives (52)
		{"tynel.sync.atomic_bool_cas", nil, []string{atomicBoolSpec, "bool", "bool"}, "bool", EffectMutate, "顺序一致地比较并交换 AtomicBool，成功返回 true"},
		{"tynel.sync.atomic_bool_destroy", nil, []string{atomicBoolSpec}, "void", EffectMutate, "幂等销毁 AtomicBool 句柄以释放运行时注册表引用"},
		{"tynel.sync.atomic_bool_load", nil, []string{atomicBoolSpec}, "bool", EffectRead, "顺序一致地读取 AtomicBool 当前值"},
		{"tynel.sync.atomic_bool_new", nil, []string{"bool"}, atomicBoolSpec, EffectAlloc, "创建顺序一致的布尔原子变量 AtomicBool"},
		{"tynel.sync.atomic_bool_store", nil, []string{atomicBoolSpec, "bool"}, "void", EffectMutate, "顺序一致地写入 AtomicBool 新值"},
		{"tynel.sync.atomic_bool_swap", nil, []string{atomicBoolSpec, "bool"}, "bool", EffectMutate, "顺序一致地替换 AtomicBool 并返回旧值"},
		{"tynel.sync.atomic_int_add", nil, []string{atomicIntSpec, "number"}, "number", EffectMutate, "顺序一致地无锁原子增减安全整数并返回新值（越界抛 RangeError）"},
		{"tynel.sync.atomic_int_cas", nil, []string{atomicIntSpec, "number", "number"}, "bool", EffectMutate, "顺序一致地比较并交换 AtomicInt，成功返回 true"},
		{"tynel.sync.atomic_int_destroy", nil, []string{atomicIntSpec}, "void", EffectMutate, "幂等销毁 AtomicInt 句柄以释放运行时注册表引用"},
		{"tynel.sync.atomic_int_load", nil, []string{atomicIntSpec}, "number", EffectRead, "顺序一致地读取 AtomicInt 当前安全整数值"},
		{"tynel.sync.atomic_int_new", nil, []string{"number"}, atomicIntSpec, EffectAlloc, "创建顺序一致的安全整数原子变量 AtomicInt（非安全整数抛 RangeError）"},
		{"tynel.sync.atomic_int_store", nil, []string{atomicIntSpec, "number"}, "void", EffectMutate, "顺序一致地写入 AtomicInt 新值（非安全整数抛 RangeError）"},
		{"tynel.sync.atomic_int_swap", nil, []string{atomicIntSpec, "number"}, "number", EffectMutate, "顺序一致地替换 AtomicInt 并返回旧值"},
		{"tynel.sync.channel_cap", []string{"T"}, []string{channelSpec}, "number", EffectRead, "返回 Channel<T> 的缓冲区容量（无缓冲通道为 0）"},
		{"tynel.sync.channel_close", []string{"T"}, []string{channelSpec}, "void", EffectMutate, "幂等关闭 Channel<T>，唤醒阻塞接收者并拒绝阻塞发送者"},
		{"tynel.sync.channel_destroy", []string{"T"}, []string{channelSpec}, "void", EffectMutate, "幂等关闭并销毁 Channel<T> 句柄，清空缓冲并释放运行时注册表引用"},
		{"tynel.sync.channel_is_closed", []string{"T"}, []string{channelSpec}, "bool", EffectRead, "非阻塞查询 Channel<T> 是否已关闭"},
		{"tynel.sync.channel_len", []string{"T"}, []string{channelSpec}, "number", EffectRead, "返回 Channel<T> 当前缓冲区内的元素个数"},
		{"tynel.sync.channel_new", []string{"T"}, []string{"number"}, channelSpec, EffectAlloc, "创建容量为 capacity（0 为无缓冲）的泛型通道 Channel<T>"},
		{"tynel.sync.channel_recv", []string{"T"}, []string{channelSpec}, "promise<" + channelRecvSpec + ">", EffectMutate, "异步从 Channel<T> 接收下一个元素，关闭排空后返回 ok=false, closed=true"},
		{"tynel.sync.channel_send", []string{"T"}, []string{channelSpec, "T"}, "promise<void>", EffectMutate, "异步向 Channel<T> 发送元素，通道关闭时以 Error 拒绝"},
		{"tynel.sync.channel_try_recv", []string{"T"}, []string{channelSpec}, channelRecvSpec, EffectMutate, "非阻塞尝试从 Channel<T> 接收一个元素，返回 ChannelRecv<T>"},
		{"tynel.sync.channel_try_send", []string{"T"}, []string{channelSpec, "T"}, "bool", EffectMutate, "非阻塞尝试向 Channel<T> 发送元素，满或无接收者返回 false，关闭时抛 Error"},
		{"tynel.sync.cond_broadcast", nil, []string{condSpec}, "void", EffectMutate, "唤醒等待在 Cond 上的全部任务并使其按序重新获取关联 Mutex"},
		{"tynel.sync.cond_destroy", nil, []string{condSpec}, "void", EffectMutate, "幂等销毁 Cond 句柄并拒绝等待者"},
		{"tynel.sync.cond_new", nil, []string{mutexSpec}, condSpec, EffectAlloc, "创建绑定到指定 Mutex 的条件变量 Cond"},
		{"tynel.sync.cond_signal", nil, []string{condSpec}, "void", EffectMutate, "唤醒等待在 Cond 上的队首任务并使其重新获取关联 Mutex"},
		{"tynel.sync.cond_wait", nil, []string{condSpec}, "promise<void>", EffectMutate, "原子释放关联 Mutex 并等待 Cond 通知，唤醒且重新持锁后落定"},
		{"tynel.sync.mutex_destroy", nil, []string{mutexSpec}, "void", EffectMutate, "幂等销毁 Mutex 句柄并拒绝等待者"},
		{"tynel.sync.mutex_lock", nil, []string{mutexSpec}, "promise<void>", EffectMutate, "异步按 FIFO 获取互斥锁 Mutex"},
		{"tynel.sync.mutex_new", nil, []string{}, mutexSpec, EffectAlloc, "创建未锁定的异步互斥锁 Mutex"},
		{"tynel.sync.mutex_try_lock", nil, []string{mutexSpec}, "bool", EffectMutate, "非阻塞尝试获取互斥锁 Mutex"},
		{"tynel.sync.mutex_unlock", nil, []string{mutexSpec}, "void", EffectMutate, "释放互斥锁并唤醒队首等待者（未锁定时抛出 Error）"},
		{"tynel.sync.once_destroy", nil, []string{onceSpec}, "void", EffectMutate, "幂等销毁 Once 句柄以释放运行时注册表引用"},
		{"tynel.sync.once_do", nil, []string{onceSpec, "fn()=>void"}, "void", EffectMutate, "保证回调在 Once 生命周期内最多执行一次"},
		{"tynel.sync.once_is_done", nil, []string{onceSpec}, "bool", EffectRead, "查询 Once 是否已完成首次执行"},
		{"tynel.sync.once_new", nil, []string{}, onceSpec, EffectAlloc, "创建新的单次执行控制对象 Once"},
		{"tynel.sync.rw_mutex_destroy", nil, []string{rwMutexSpec}, "void", EffectMutate, "幂等销毁 RWMutex 句柄并拒绝等待者"},
		{"tynel.sync.rw_mutex_lock", nil, []string{rwMutexSpec}, "promise<void>", EffectMutate, "异步获取 RWMutex 独占写锁"},
		{"tynel.sync.rw_mutex_new", nil, []string{}, rwMutexSpec, EffectAlloc, "创建新的写者优先读写锁 RWMutex"},
		{"tynel.sync.rw_mutex_r_lock", nil, []string{rwMutexSpec}, "promise<void>", EffectMutate, "异步获取 RWMutex 共享读锁"},
		{"tynel.sync.rw_mutex_r_unlock", nil, []string{rwMutexSpec}, "void", EffectMutate, "释放一个 RWMutex 共享读锁（无活跃读锁时抛出 Error）"},
		{"tynel.sync.rw_mutex_try_lock", nil, []string{rwMutexSpec}, "bool", EffectMutate, "非阻塞尝试获取 RWMutex 独占写锁"},
		{"tynel.sync.rw_mutex_try_r_lock", nil, []string{rwMutexSpec}, "bool", EffectMutate, "非阻塞尝试获取 RWMutex 共享读锁"},
		{"tynel.sync.rw_mutex_unlock", nil, []string{rwMutexSpec}, "void", EffectMutate, "释放 RWMutex 独占写锁并唤醒等待读者或写者（未写锁定时抛出 Error）"},
		{"tynel.sync.select_recv", []string{"T"}, []string{channelSpec, "fn(" + channelRecvSpec + ")=>void"}, selectCaseSpec, EffectAlloc, "构造异步多路选择接收分支 SelectCase（选中后回调强类型 ChannelRecv<T>）"},
		{"tynel.sync.select_send", []string{"T"}, []string{channelSpec, "T", "fn()=>void"}, selectCaseSpec, EffectAlloc, "构造异步多路选择发送分支 SelectCase（发送成功后触发回调）"},
		{"tynel.sync.select_timeout", nil, []string{"number", "fn()=>void"}, selectCaseSpec, EffectClock, "构造毫秒超时分支 SelectCase（到期后触发回调）"},
		{"tynel.sync.select_try", nil, []string{"array<" + selectCaseSpec + ">"}, "number", EffectMutate, "非阻塞多路选择：轮转检查就绪分支并执行其回调返回下标，无就绪返回 -1"},
		{"tynel.sync.select_wait", nil, []string{"array<" + selectCaseSpec + ">"}, "promise<number>", EffectMutate, "异步多路选择：公平等待任一分支就绪，执行其回调并落定为分支下标"},
		{"tynel.sync.semaphore_acquire", nil, []string{semaphoreSpec, "number"}, "promise<void>", EffectMutate, "异步按 FIFO 获取 n 个信号量许可"},
		{"tynel.sync.semaphore_available", nil, []string{semaphoreSpec}, "number", EffectRead, "返回 Semaphore 当前可用许可数"},
		{"tynel.sync.semaphore_destroy", nil, []string{semaphoreSpec}, "void", EffectMutate, "幂等销毁 Semaphore 句柄并拒绝等待者"},
		{"tynel.sync.semaphore_new", nil, []string{"number"}, semaphoreSpec, EffectAlloc, "创建容量上限为 permits 的加权计数信号量 Semaphore"},
		{"tynel.sync.semaphore_release", nil, []string{semaphoreSpec, "number"}, "void", EffectMutate, "归还 n 个信号量许可并唤醒队首可满足等待者（超限抛出 RangeError）"},
		{"tynel.sync.semaphore_try_acquire", nil, []string{semaphoreSpec, "number"}, "bool", EffectMutate, "非阻塞尝试获取 n 个信号量许可"},
		{"tynel.sync.wait_group_add", nil, []string{waitGroupSpec, "number"}, "void", EffectMutate, "按整数增量调整 WaitGroup 计数（为负抛出 RangeError，归零唤醒等待者）"},
		{"tynel.sync.wait_group_destroy", nil, []string{waitGroupSpec}, "void", EffectMutate, "幂等销毁 WaitGroup 句柄并拒绝等待者"},
		{"tynel.sync.wait_group_done", nil, []string{waitGroupSpec}, "void", EffectMutate, "将 WaitGroup 计数减 1"},
		{"tynel.sync.wait_group_new", nil, []string{}, waitGroupSpec, EffectAlloc, "创建计数为 0 的异步 WaitGroup"},
		{"tynel.sync.wait_group_wait", nil, []string{waitGroupSpec}, "promise<void>", EffectMutate, "异步等待 WaitGroup 计数归零"},

		// @tynel/gfx (9)
		{"tynel.gfx.create_renderer", nil, []string{}, "number", EffectAlloc, "创建原生图形渲染器句柄（darwin/arm64 优先 Metal，无 GPU 时自动回退 CPU 参考光栅器）"},
		{"tynel.gfx.destroy_renderer", nil, []string{"number"}, "void", EffectMutate, "销毁图形渲染器句柄并释放底层 GPU 管线与共享缓冲"},
		{"tynel.gfx.renderer_backend", nil, []string{"number"}, "string", EffectRead, "返回指定渲染器当前使用的后端名称（\"metal\" 或 \"cpu\"）"},
		{"tynel.gfx.present_layer", nil, []string{"number", "number", "bytes", "number", "number", "number", "bool"}, "bool", EffectIO, "解码紧凑 Display List 并向原生 CAMetalLayer 呈递一帧（支持 live resize 事务同步）"},
		{"tynel.gfx.render_offscreen", nil, []string{"number", "bytes", "number", "number", "number"}, "bytes", EffectAlloc, "解码 Display List 并离屏渲染为 BGRA8Unorm 像素字节缓冲"},
		{"tynel.gfx.last_draw_call_count", nil, []string{"number"}, "number", EffectRead, "返回最近一帧批处理合并后的 DrawCall 次数"},
		{"tynel.gfx.last_instance_count", nil, []string{"number"}, "number", EffectRead, "返回最近一帧提交的图元实例总数"},
		{"tynel.gfx.last_frame_time_us", nil, []string{"number"}, "number", EffectRead, "返回最近一帧渲染耗时（微秒）"},
		{"tynel.gfx.pack_rgba", nil, []string{"number", "number", "number", "number"}, "number", EffectPure, "将 4 个 [0, 255] RGBA 通道值打包为 0xRRGGBBAA 颜色整数"},

		// @tynel/font (19)
		{"tynel.font.layout_text", nil, []string{"string", "string", "number", "number", "number", "bool"}, "number", EffectAlloc, "执行原生多行文本排版（CoreText + 系统 CJK/Emoji 回退）并返回不透明布局句柄"},
		{"tynel.font.layout_destroy", nil, []string{"number"}, "void", EffectMutate, "销毁文本布局句柄并释放底层 CoreText 字体引用"},
		{"tynel.font.layout_backend", nil, []string{"number"}, "string", EffectRead, "返回文本布局后端名称（\"coretext\" 或 \"fallback\"）"},
		{"tynel.font.layout_width", nil, []string{"number"}, "number", EffectRead, "返回排版结果逻辑宽度（pt）"},
		{"tynel.font.layout_height", nil, []string{"number"}, "number", EffectRead, "返回排版结果逻辑高度（pt）"},
		{"tynel.font.layout_line_count", nil, []string{"number"}, "number", EffectRead, "返回排版后的总行数"},
		{"tynel.font.layout_hit_test", nil, []string{"number", "number", "number"}, "number", EffectRead, "将局部逻辑坐标 (x, y) 映射到最近的合法 UTF-16 码元偏移"},
		{"tynel.font.layout_caret_x", nil, []string{"number", "number"}, "number", EffectRead, "返回指定 UTF-16 偏移处光标的逻辑 X 坐标"},
		{"tynel.font.layout_caret_y", nil, []string{"number", "number"}, "number", EffectRead, "返回指定 UTF-16 偏移处光标的逻辑 Y 坐标"},
		{"tynel.font.layout_caret_height", nil, []string{"number", "number"}, "number", EffectRead, "返回指定 UTF-16 偏移处光标的逻辑高度"},
		{"tynel.font.layout_selection_count", nil, []string{"number", "number", "number"}, "number", EffectRead, "计算 UTF-16 选区覆盖的逐行高亮矩形总数"},
		{"tynel.font.layout_selection_x", nil, []string{"number", "number", "number", "number"}, "number", EffectRead, "返回选区第 index 个高亮矩形的逻辑 X 坐标"},
		{"tynel.font.layout_selection_y", nil, []string{"number", "number", "number", "number"}, "number", EffectRead, "返回选区第 index 个高亮矩形的逻辑 Y 坐标"},
		{"tynel.font.layout_selection_width", nil, []string{"number", "number", "number", "number"}, "number", EffectRead, "返回选区第 index 个高亮矩形的逻辑宽度"},
		{"tynel.font.layout_selection_height", nil, []string{"number", "number", "number", "number"}, "number", EffectRead, "返回选区第 index 个高亮矩形的逻辑高度"},
		{"tynel.font.layout_emit_glyphs", nil, []string{"number", "bytes", "number", "number", "number", "number"}, "number", EffectMutate, "按需光栅化字形进共享图集并将 OpGlyphRun 命令追加写入 Display List Bytes 缓冲"},
		{"tynel.font.atlas_r8_count", nil, []string{}, "number", EffectRead, "返回共享 R8 灰度字形图集中当前缓存的字形条目数"},
		{"tynel.font.atlas_color_count", nil, []string{}, "number", EffectRead, "返回共享 BGRA8 彩色 Emoji 图集中当前缓存的字形条目数"},
		{"tynel.font.atlas_revision", nil, []string{}, "number", EffectRead, "返回共享字形图集的累计内容版本号"},
	}

	out := make(map[string]Binding, len(pureSpecs)+len(processSpecs)+len(ioSpecs)+len(clockSpecs)+len(specBindings))
	registerGroup := func(effect Effect, group []bindingSpec) {
		for _, spec := range group {
			out[spec.id] = Binding{
				ID:      spec.id,
				Params:  append([]int{}, spec.params...),
				Result:  spec.result,
				Effect:  effect,
				Targets: append([]string{}, targets...),
				Doc:     spec.doc,
			}
		}
	}
	registerGroup(EffectPure, pureSpecs)
	registerGroup(EffectProcess, processSpecs)
	registerGroup(EffectIO, ioSpecs)
	registerGroup(EffectClock, clockSpecs)
	for _, spec := range specBindings {
		out[spec.id] = Binding{
			ID:         spec.id,
			TypeParams: append([]string(nil), spec.typeParams...),
			ParamSpecs: append([]string{}, spec.params...),
			ResultSpec: spec.result,
			Effect:     spec.effect,
			Targets:    append([]string{}, targets...),
			Doc:        spec.doc,
		}
	}
	return out
}

// Lookup 按稳定 Native ID 查找绑定。返回的切片副本与原表隔离。
func Lookup(id string) (Binding, bool) {
	b, ok := registry[id]
	if !ok {
		return Binding{}, false
	}
	if len(b.TypeParams) > 0 {
		b.TypeParams = append([]string{}, b.TypeParams...)
	}
	if b.Params != nil {
		b.Params = append([]int{}, b.Params...)
	}
	if b.ParamSpecs != nil {
		b.ParamSpecs = append([]string{}, b.ParamSpecs...)
	}
	b.Targets = append([]string{}, b.Targets...)
	return b, true
}

// AllowsVoidTypeArg 报告指定原生绑定是否允许将 void 作为泛型类型实参（如 Promise<void> / Task<void>）。
func AllowsVoidTypeArg(id string) bool {
	switch id {
	case "tynel.async.with_timeout",
		"tynel.async.task_spawn",
		"tynel.async.task_spawn_with_token",
		"tynel.async.task_await",
		"tynel.async.task_cancel",
		"tynel.async.task_is_done",
		"tynel.async.task_is_cancelled":
		return true
	}
	return false
}

// SupportsTarget 报告绑定是否声明支持指定目标平台。
func SupportsTarget(b Binding, target string) bool {
	for _, item := range b.Targets {
		if item == target {
			return true
		}
	}
	return false
}

// All 返回按 ID 升序排列的全部已注册原生绑定。
func All() []Binding {
	keys := make([]string, 0, len(registry))
	for k := range registry {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Binding, 0, len(keys))
	for _, k := range keys {
		b, _ := Lookup(k)
		out = append(out, b)
	}
	return out
}

// Current 返回当前 Native ABI 的结构化快照。
func Current() Snapshot {
	return Snapshot{
		SchemaVersion:    1,
		Name:             Name,
		Version:          Version,
		Target:           DefaultTarget,
		SupportedTargets: SupportedTargets(),
		Bindings:         All(),
	}
}

// Encode 返回稳定的缩进 JSON（末尾换行），不转义 `<` 与 `>` 便于阅读泛型模式。
func Encode() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(Current()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Digest 返回 Native ABI 快照的规范 SHA256 十六进制摘要。
func Digest() string {
	data, err := Encode()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
