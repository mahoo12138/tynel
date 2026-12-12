//go:build darwin && arm64 && !cgo

#include "textflag.h"

// void x_cgo_init(G *g, void (*setg_gcc)(G*))
TEXT x_cgo_init(SB),NOSPLIT|NOFRAME,$0
	MOVD	R1, ·fakecgoSetgGCC(SB)
	RET

TEXT x_cgo_notify_runtime_init_done(SB),NOSPLIT|NOFRAME,$0
	RET

// void x_cgo_setenv(char **arg) -> setenv(arg[0], arg[1], 1)
TEXT x_cgo_setenv(SB),NOSPLIT|NOFRAME,$0
	SUB	$16, RSP
	STP	(R29, R30), 0(RSP)
	MOVD	8(R0), R1
	MOVD	0(R0), R0
	MOVD	$1, R2
	BL	libc_setenv(SB)
	LDP	0(RSP), (R29, R30)
	ADD	$16, RSP
	RET

// void x_cgo_unsetenv(char **arg) -> unsetenv(arg[0])
TEXT x_cgo_unsetenv(SB),NOSPLIT|NOFRAME,$0
	SUB	$16, RSP
	STP	(R29, R30), 0(RSP)
	MOVD	0(R0), R0
	BL	libc_unsetenv(SB)
	LDP	0(RSP), (R29, R30)
	ADD	$16, RSP
	RET

// void x_cgo_thread_start(cgothreadstart *ts)
// cgothreadstart = { g (0), tls (8), fn (16) }
// 栈布局（160 字节，16 字节对齐）：
//   0..15:   (R29, R30)
//   16..31:  (R19, R20)
//   32..47:  (R21, R22)
//   48..55:  pthread_t p
//   56..59:  uint32 sigAll
//   60..63:  uint32 sigOld
//   64..143: pthread_attr_t attr (darwin/arm64 = 64 bytes)
TEXT x_cgo_thread_start(SB),NOSPLIT|NOFRAME,$0
	SUB	$160, RSP
	STP	(R29, R30), 0(RSP)
	STP	(R19, R20), 16(RSP)
	STP	(R21, R22), 32(RSP)

	MOVD	R0, R19 // R19 = ts

	// 堆上复制 cgothreadstart（24 字节），避免调用方栈帧提前返回失效
	MOVD	$24, R0
	BL	libc_malloc(SB)
	MOVD	R0, R20 // R20 = tsCopy
	MOVD	0(R19), R1
	MOVD	8(R19), R2
	MOVD	16(R19), R3
	MOVD	R1, 0(R20)
	MOVD	R2, 8(R20)
	MOVD	R3, 16(R20)

	// 屏蔽全部信号（SIG_SETMASK = 3）
	MOVW	$-1, R0
	MOVW	R0, 56(RSP)
	MOVW	$3, R0
	ADD	$56, RSP, R1
	ADD	$60, RSP, R2
	BL	libc_pthread_sigmask(SB)

	// 初始化 detached pthread_attr_t
	ADD	$64, RSP, R0
	BL	libc_pthread_attr_init(SB)
	ADD	$64, RSP, R0
	MOVW	$2, R1 // PTHREAD_CREATE_DETACHED
	BL	libc_pthread_attr_setdetachstate(SB)

	// 继承父线程栈大小并写入 ts->g->stack.hi (offset 8)
	BL	libc_pthread_self(SB)
	BL	libc_pthread_get_stacksize_np(SB)
	MOVD	R0, R21 // R21 = stacksize
	ADD	$64, RSP, R0
	MOVD	R21, R1
	BL	libc_pthread_attr_setstacksize(SB)
	MOVD	0(R20), R22 // R22 = ts->g
	MOVD	R21, 8(R22) // ts->g->stack.hi = stacksize

	// pthread_create(&p, &attr, fakecgoThreadEntry, tsCopy)
	ADD	$48, RSP, R0
	ADD	$64, RSP, R1
	MOVD	$·fakecgoThreadEntry(SB), R2
	MOVD	R20, R3
	BL	libc_pthread_create(SB)

	// 清理 attr 并恢复信号掩码
	ADD	$64, RSP, R0
	BL	libc_pthread_attr_destroy(SB)
	MOVW	$3, R0
	ADD	$60, RSP, R1
	MOVD	ZR, R2
	BL	libc_pthread_sigmask(SB)

	LDP	32(RSP), (R21, R22)
	LDP	16(RSP), (R19, R20)
	LDP	0(RSP), (R29, R30)
	ADD	$160, RSP
	RET

// void* fakecgoThreadEntry(void *tsCopy)
TEXT ·fakecgoThreadEntry(SB),NOSPLIT|NOFRAME,$0
	SUB	$176, RSP
	STP	(R29, R30), 0(RSP)
	STP	(R19, R20), 16(RSP)
	STP	(R21, R22), 32(RSP)
	STP	(R23, R24), 48(RSP)
	STP	(R25, R26), 64(RSP)
	STP	(R27, g), 80(RSP)
	FMOVD	F8, 96(RSP)
	FMOVD	F9, 104(RSP)
	FMOVD	F10, 112(RSP)
	FMOVD	F11, 120(RSP)
	FMOVD	F12, 128(RSP)
	FMOVD	F13, 136(RSP)
	FMOVD	F14, 144(RSP)
	FMOVD	F15, 152(RSP)

	MOVD	0(R0), R19  // g
	MOVD	16(R0), R20 // fn (runtime.mstart)
	BL	libc_free(SB)

	MOVD	R19, R0
	MOVD	·fakecgoSetgGCC(SB), R1
	BL	(R1)
	BL	(R20)

	FMOVD	152(RSP), F15
	FMOVD	144(RSP), F14
	FMOVD	136(RSP), F13
	FMOVD	128(RSP), F12
	FMOVD	120(RSP), F11
	FMOVD	112(RSP), F10
	FMOVD	104(RSP), F9
	FMOVD	96(RSP), F8
	LDP	80(RSP), (R27, g)
	LDP	64(RSP), (R25, R26)
	LDP	48(RSP), (R23, R24)
	LDP	32(RSP), (R21, R22)
	LDP	16(RSP), (R19, R20)
	LDP	0(RSP), (R29, R30)
	ADD	$176, RSP
	MOVD	ZR, R0
	RET
