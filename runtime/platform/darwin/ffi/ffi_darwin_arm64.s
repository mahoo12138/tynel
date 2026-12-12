//go:build darwin && arm64

#include "textflag.h"

// ffiCallTrampoline 在系统栈上以完整 AAPCS64 约定调用 frame->Fn。
// 入口由 syscall.syscall6 传入：R0 = *CallFrame。
TEXT ·ffiCallTrampoline(SB),NOSPLIT|NOFRAME,$0
	SUB	$32, RSP
	STP	(R29, R30), 0(RSP)
	MOVD	R19, 16(RSP)
	MOVD	R0, R19

	// 加载目标函数指针与 8 个通用寄存器参数 x0..x7
	MOVD	0(R19), R9
	MOVD	8(R19), R0
	MOVD	16(R19), R1
	MOVD	24(R19), R2
	MOVD	32(R19), R3
	MOVD	40(R19), R4
	MOVD	48(R19), R5
	MOVD	56(R19), R6
	MOVD	64(R19), R7

	// 加载 8 个浮点寄存器参数 d0..d7
	FMOVD	72(R19), F0
	FMOVD	80(R19), F1
	FMOVD	88(R19), F2
	FMOVD	96(R19), F3
	FMOVD	104(R19), F4
	FMOVD	112(R19), F5
	FMOVD	120(R19), F6
	FMOVD	128(R19), F7

	BL	(R9)

	// 写回通用与浮点返回值（覆盖整数、指针、NSRange、CGFloat、CGPoint、CGSize、CGRect）
	MOVD	R0, 136(R19)
	MOVD	R1, 144(R19)
	FMOVD	F0, 152(R19)
	FMOVD	F1, 160(R19)
	FMOVD	F2, 168(R19)
	FMOVD	F3, 176(R19)

	// 返回 0 给 syscall6，避免负哨兵值触发 errno 误判
	MOVD	$0, R0
	MOVD	16(RSP), R19
	LDP	0(RSP), (R29, R30)
	ADD	$32, RSP
	RET

TEXT ·libcDlopenTrampoline(SB),NOSPLIT,$0-0
	JMP	libc_dlopen(SB)

TEXT ·libcDlsymTrampoline(SB),NOSPLIT,$0-0
	JMP	libc_dlsym(SB)

TEXT ·libcDlerrorTrampoline(SB),NOSPLIT,$0-0
	JMP	libc_dlerror(SB)

TEXT ·libcPthreadMainNPTrampoline(SB),NOSPLIT,$0-0
	JMP	libc_pthread_main_np(SB)

TEXT ·trampolinePCs(SB),NOSPLIT,$0-40
	MOVD	$·ffiCallTrampoline(SB), R0
	MOVD	R0, ffiCall+0(FP)
	MOVD	$·libcDlopenTrampoline(SB), R0
	MOVD	R0, dlopen+8(FP)
	MOVD	$·libcDlsymTrampoline(SB), R0
	MOVD	R0, dlsym+16(FP)
	MOVD	$·libcDlerrorTrampoline(SB), R0
	MOVD	R0, dlerror+24(FP)
	MOVD	$·libcPthreadMainNPTrampoline(SB), R0
	MOVD	R0, pthreadMain+32(FP)
	RET
