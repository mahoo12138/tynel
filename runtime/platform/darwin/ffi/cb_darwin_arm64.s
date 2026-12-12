//go:build darwin && arm64

#include "textflag.h"

TEXT ·cbSlotPC(SB),NOSPLIT,$0-16
	MOVD	slot+0(FP), R0
	MOVD	$·cbSlotPtrs(SB), R1
	MOVD	(R1)(R0<<3), R2
	MOVD	R2, ret+8(FP)
	RET

// cbCommon 保存全部 AAPCS64 被调用者保存寄存器，将入参打包到栈上 CallbackFrame，
// 通过 runtime·cgocallback 切回 Go 运行时执行回调，再将返回值还原到 R0/R1/F0..F3。
//
// 栈布局（总计 384 字节，16 字节对齐）：
//   0..31:    cgocallback 参数区 (8(RSP)=fn, 16(RSP)=frame, 24(RSP)=ctxt)
//   32..111:  R19..R27, g (10 * 8 = 80)
//   112..175: F8..F15  (8 * 8 = 64)
//   176..191: R29, R30 (2 * 8 = 16)
//   192..375: CallbackFrame (184 字节：Slot + X[8] + D[8] + RetX0..RetD3)
TEXT ·cbCommon(SB),NOSPLIT|NOFRAME,$0
	SUB	$384, RSP

	// 保存 AAPCS64 callee-saved 通用与浮点寄存器
	STP	(R19, R20), 32(RSP)
	STP	(R21, R22), 48(RSP)
	STP	(R23, R24), 64(RSP)
	STP	(R25, R26), 80(RSP)
	STP	(R27, g), 96(RSP)
	FMOVD	F8, 112(RSP)
	FMOVD	F9, 120(RSP)
	FMOVD	F10, 128(RSP)
	FMOVD	F11, 136(RSP)
	FMOVD	F12, 144(RSP)
	FMOVD	F13, 152(RSP)
	FMOVD	F14, 160(RSP)
	FMOVD	F15, 168(RSP)
	STP	(R29, R30), 176(RSP)

	// R19 = &CallbackFrame (RSP + 192)
	ADD	$192, RSP, R19

	// 写入 Slot 与入参 X[0..7] / D[0..7]
	MOVD	R9, 0(R19)
	MOVD	R0, 8(R19)
	MOVD	R1, 16(R19)
	MOVD	R2, 24(R19)
	MOVD	R3, 32(R19)
	MOVD	R4, 40(R19)
	MOVD	R5, 48(R19)
	MOVD	R6, 56(R19)
	MOVD	R7, 64(R19)
	FMOVD	F0, 72(R19)
	FMOVD	F1, 80(R19)
	FMOVD	F2, 88(R19)
	FMOVD	F3, 96(R19)
	FMOVD	F4, 104(R19)
	FMOVD	F5, 112(R19)
	FMOVD	F6, 120(R19)
	FMOVD	F7, 128(R19)

	// 清零返回值槽位 RetX0..RetD3
	MOVD	ZR, 136(R19)
	MOVD	ZR, 144(R19)
	MOVD	ZR, 152(R19)
	MOVD	ZR, 160(R19)
	MOVD	ZR, 168(R19)
	MOVD	ZR, 176(R19)

	// 准备 runtime·cgocallback(fn, frame, ctxt) 参数：
	// cgocallbackg1 直接以 cb(frame) 形式把 R19 (&CallbackFrame) 传给 cbDispatch(raw unsafe.Pointer)。
	MOVD	·cbDispatchPC(SB), R10
	MOVD	R10, 8(RSP)
	MOVD	R19, 16(RSP)
	MOVD	ZR, 24(RSP)

	BL	runtime·load_g(SB)
	BL	runtime·cgocallback(SB)

	// 读出返回值到 AAPCS64 返回寄存器
	ADD	$192, RSP, R19
	MOVD	136(R19), R0
	MOVD	144(R19), R1
	FMOVD	152(R19), F0
	FMOVD	160(R19), F1
	FMOVD	168(R19), F2
	FMOVD	176(R19), F3

	// 恢复 callee-saved 寄存器与栈指针
	LDP	32(RSP), (R19, R20)
	LDP	48(RSP), (R21, R22)
	LDP	64(RSP), (R23, R24)
	LDP	80(RSP), (R25, R26)
	LDP	96(RSP), (R27, g)
	FMOVD	112(RSP), F8
	FMOVD	120(RSP), F9
	FMOVD	128(RSP), F10
	FMOVD	136(RSP), F11
	FMOVD	144(RSP), F12
	FMOVD	152(RSP), F13
	FMOVD	160(RSP), F14
	FMOVD	168(RSP), F15
	LDP	176(RSP), (R29, R30)

	ADD	$384, RSP
	RET


TEXT ·cbSlot0(SB),NOSPLIT|NOFRAME,$0
	MOVD	$0, R9
	B	·cbCommon(SB)

TEXT ·cbSlot1(SB),NOSPLIT|NOFRAME,$0
	MOVD	$1, R9
	B	·cbCommon(SB)

TEXT ·cbSlot2(SB),NOSPLIT|NOFRAME,$0
	MOVD	$2, R9
	B	·cbCommon(SB)

TEXT ·cbSlot3(SB),NOSPLIT|NOFRAME,$0
	MOVD	$3, R9
	B	·cbCommon(SB)

TEXT ·cbSlot4(SB),NOSPLIT|NOFRAME,$0
	MOVD	$4, R9
	B	·cbCommon(SB)

TEXT ·cbSlot5(SB),NOSPLIT|NOFRAME,$0
	MOVD	$5, R9
	B	·cbCommon(SB)

TEXT ·cbSlot6(SB),NOSPLIT|NOFRAME,$0
	MOVD	$6, R9
	B	·cbCommon(SB)

TEXT ·cbSlot7(SB),NOSPLIT|NOFRAME,$0
	MOVD	$7, R9
	B	·cbCommon(SB)

TEXT ·cbSlot8(SB),NOSPLIT|NOFRAME,$0
	MOVD	$8, R9
	B	·cbCommon(SB)

TEXT ·cbSlot9(SB),NOSPLIT|NOFRAME,$0
	MOVD	$9, R9
	B	·cbCommon(SB)

TEXT ·cbSlot10(SB),NOSPLIT|NOFRAME,$0
	MOVD	$10, R9
	B	·cbCommon(SB)

TEXT ·cbSlot11(SB),NOSPLIT|NOFRAME,$0
	MOVD	$11, R9
	B	·cbCommon(SB)

TEXT ·cbSlot12(SB),NOSPLIT|NOFRAME,$0
	MOVD	$12, R9
	B	·cbCommon(SB)

TEXT ·cbSlot13(SB),NOSPLIT|NOFRAME,$0
	MOVD	$13, R9
	B	·cbCommon(SB)

TEXT ·cbSlot14(SB),NOSPLIT|NOFRAME,$0
	MOVD	$14, R9
	B	·cbCommon(SB)

TEXT ·cbSlot15(SB),NOSPLIT|NOFRAME,$0
	MOVD	$15, R9
	B	·cbCommon(SB)

TEXT ·cbSlot16(SB),NOSPLIT|NOFRAME,$0
	MOVD	$16, R9
	B	·cbCommon(SB)

TEXT ·cbSlot17(SB),NOSPLIT|NOFRAME,$0
	MOVD	$17, R9
	B	·cbCommon(SB)

TEXT ·cbSlot18(SB),NOSPLIT|NOFRAME,$0
	MOVD	$18, R9
	B	·cbCommon(SB)

TEXT ·cbSlot19(SB),NOSPLIT|NOFRAME,$0
	MOVD	$19, R9
	B	·cbCommon(SB)

TEXT ·cbSlot20(SB),NOSPLIT|NOFRAME,$0
	MOVD	$20, R9
	B	·cbCommon(SB)

TEXT ·cbSlot21(SB),NOSPLIT|NOFRAME,$0
	MOVD	$21, R9
	B	·cbCommon(SB)

TEXT ·cbSlot22(SB),NOSPLIT|NOFRAME,$0
	MOVD	$22, R9
	B	·cbCommon(SB)

TEXT ·cbSlot23(SB),NOSPLIT|NOFRAME,$0
	MOVD	$23, R9
	B	·cbCommon(SB)

TEXT ·cbSlot24(SB),NOSPLIT|NOFRAME,$0
	MOVD	$24, R9
	B	·cbCommon(SB)

TEXT ·cbSlot25(SB),NOSPLIT|NOFRAME,$0
	MOVD	$25, R9
	B	·cbCommon(SB)

TEXT ·cbSlot26(SB),NOSPLIT|NOFRAME,$0
	MOVD	$26, R9
	B	·cbCommon(SB)

TEXT ·cbSlot27(SB),NOSPLIT|NOFRAME,$0
	MOVD	$27, R9
	B	·cbCommon(SB)

TEXT ·cbSlot28(SB),NOSPLIT|NOFRAME,$0
	MOVD	$28, R9
	B	·cbCommon(SB)

TEXT ·cbSlot29(SB),NOSPLIT|NOFRAME,$0
	MOVD	$29, R9
	B	·cbCommon(SB)

TEXT ·cbSlot30(SB),NOSPLIT|NOFRAME,$0
	MOVD	$30, R9
	B	·cbCommon(SB)

TEXT ·cbSlot31(SB),NOSPLIT|NOFRAME,$0
	MOVD	$31, R9
	B	·cbCommon(SB)

TEXT ·cbSlot32(SB),NOSPLIT|NOFRAME,$0
	MOVD	$32, R9
	B	·cbCommon(SB)

TEXT ·cbSlot33(SB),NOSPLIT|NOFRAME,$0
	MOVD	$33, R9
	B	·cbCommon(SB)

TEXT ·cbSlot34(SB),NOSPLIT|NOFRAME,$0
	MOVD	$34, R9
	B	·cbCommon(SB)

TEXT ·cbSlot35(SB),NOSPLIT|NOFRAME,$0
	MOVD	$35, R9
	B	·cbCommon(SB)

TEXT ·cbSlot36(SB),NOSPLIT|NOFRAME,$0
	MOVD	$36, R9
	B	·cbCommon(SB)

TEXT ·cbSlot37(SB),NOSPLIT|NOFRAME,$0
	MOVD	$37, R9
	B	·cbCommon(SB)

TEXT ·cbSlot38(SB),NOSPLIT|NOFRAME,$0
	MOVD	$38, R9
	B	·cbCommon(SB)

TEXT ·cbSlot39(SB),NOSPLIT|NOFRAME,$0
	MOVD	$39, R9
	B	·cbCommon(SB)

TEXT ·cbSlot40(SB),NOSPLIT|NOFRAME,$0
	MOVD	$40, R9
	B	·cbCommon(SB)

TEXT ·cbSlot41(SB),NOSPLIT|NOFRAME,$0
	MOVD	$41, R9
	B	·cbCommon(SB)

TEXT ·cbSlot42(SB),NOSPLIT|NOFRAME,$0
	MOVD	$42, R9
	B	·cbCommon(SB)

TEXT ·cbSlot43(SB),NOSPLIT|NOFRAME,$0
	MOVD	$43, R9
	B	·cbCommon(SB)

TEXT ·cbSlot44(SB),NOSPLIT|NOFRAME,$0
	MOVD	$44, R9
	B	·cbCommon(SB)

TEXT ·cbSlot45(SB),NOSPLIT|NOFRAME,$0
	MOVD	$45, R9
	B	·cbCommon(SB)

TEXT ·cbSlot46(SB),NOSPLIT|NOFRAME,$0
	MOVD	$46, R9
	B	·cbCommon(SB)

TEXT ·cbSlot47(SB),NOSPLIT|NOFRAME,$0
	MOVD	$47, R9
	B	·cbCommon(SB)

TEXT ·cbSlot48(SB),NOSPLIT|NOFRAME,$0
	MOVD	$48, R9
	B	·cbCommon(SB)

TEXT ·cbSlot49(SB),NOSPLIT|NOFRAME,$0
	MOVD	$49, R9
	B	·cbCommon(SB)

TEXT ·cbSlot50(SB),NOSPLIT|NOFRAME,$0
	MOVD	$50, R9
	B	·cbCommon(SB)

TEXT ·cbSlot51(SB),NOSPLIT|NOFRAME,$0
	MOVD	$51, R9
	B	·cbCommon(SB)

TEXT ·cbSlot52(SB),NOSPLIT|NOFRAME,$0
	MOVD	$52, R9
	B	·cbCommon(SB)

TEXT ·cbSlot53(SB),NOSPLIT|NOFRAME,$0
	MOVD	$53, R9
	B	·cbCommon(SB)

TEXT ·cbSlot54(SB),NOSPLIT|NOFRAME,$0
	MOVD	$54, R9
	B	·cbCommon(SB)

TEXT ·cbSlot55(SB),NOSPLIT|NOFRAME,$0
	MOVD	$55, R9
	B	·cbCommon(SB)

TEXT ·cbSlot56(SB),NOSPLIT|NOFRAME,$0
	MOVD	$56, R9
	B	·cbCommon(SB)

TEXT ·cbSlot57(SB),NOSPLIT|NOFRAME,$0
	MOVD	$57, R9
	B	·cbCommon(SB)

TEXT ·cbSlot58(SB),NOSPLIT|NOFRAME,$0
	MOVD	$58, R9
	B	·cbCommon(SB)

TEXT ·cbSlot59(SB),NOSPLIT|NOFRAME,$0
	MOVD	$59, R9
	B	·cbCommon(SB)

TEXT ·cbSlot60(SB),NOSPLIT|NOFRAME,$0
	MOVD	$60, R9
	B	·cbCommon(SB)

TEXT ·cbSlot61(SB),NOSPLIT|NOFRAME,$0
	MOVD	$61, R9
	B	·cbCommon(SB)

TEXT ·cbSlot62(SB),NOSPLIT|NOFRAME,$0
	MOVD	$62, R9
	B	·cbCommon(SB)

TEXT ·cbSlot63(SB),NOSPLIT|NOFRAME,$0
	MOVD	$63, R9
	B	·cbCommon(SB)

DATA ·cbSlotPtrs+0(SB)/8, $·cbSlot0(SB)

DATA ·cbSlotPtrs+8(SB)/8, $·cbSlot1(SB)

DATA ·cbSlotPtrs+16(SB)/8, $·cbSlot2(SB)

DATA ·cbSlotPtrs+24(SB)/8, $·cbSlot3(SB)

DATA ·cbSlotPtrs+32(SB)/8, $·cbSlot4(SB)

DATA ·cbSlotPtrs+40(SB)/8, $·cbSlot5(SB)

DATA ·cbSlotPtrs+48(SB)/8, $·cbSlot6(SB)

DATA ·cbSlotPtrs+56(SB)/8, $·cbSlot7(SB)

DATA ·cbSlotPtrs+64(SB)/8, $·cbSlot8(SB)

DATA ·cbSlotPtrs+72(SB)/8, $·cbSlot9(SB)

DATA ·cbSlotPtrs+80(SB)/8, $·cbSlot10(SB)

DATA ·cbSlotPtrs+88(SB)/8, $·cbSlot11(SB)

DATA ·cbSlotPtrs+96(SB)/8, $·cbSlot12(SB)

DATA ·cbSlotPtrs+104(SB)/8, $·cbSlot13(SB)

DATA ·cbSlotPtrs+112(SB)/8, $·cbSlot14(SB)

DATA ·cbSlotPtrs+120(SB)/8, $·cbSlot15(SB)

DATA ·cbSlotPtrs+128(SB)/8, $·cbSlot16(SB)

DATA ·cbSlotPtrs+136(SB)/8, $·cbSlot17(SB)

DATA ·cbSlotPtrs+144(SB)/8, $·cbSlot18(SB)

DATA ·cbSlotPtrs+152(SB)/8, $·cbSlot19(SB)

DATA ·cbSlotPtrs+160(SB)/8, $·cbSlot20(SB)

DATA ·cbSlotPtrs+168(SB)/8, $·cbSlot21(SB)

DATA ·cbSlotPtrs+176(SB)/8, $·cbSlot22(SB)

DATA ·cbSlotPtrs+184(SB)/8, $·cbSlot23(SB)

DATA ·cbSlotPtrs+192(SB)/8, $·cbSlot24(SB)

DATA ·cbSlotPtrs+200(SB)/8, $·cbSlot25(SB)

DATA ·cbSlotPtrs+208(SB)/8, $·cbSlot26(SB)

DATA ·cbSlotPtrs+216(SB)/8, $·cbSlot27(SB)

DATA ·cbSlotPtrs+224(SB)/8, $·cbSlot28(SB)

DATA ·cbSlotPtrs+232(SB)/8, $·cbSlot29(SB)

DATA ·cbSlotPtrs+240(SB)/8, $·cbSlot30(SB)

DATA ·cbSlotPtrs+248(SB)/8, $·cbSlot31(SB)

DATA ·cbSlotPtrs+256(SB)/8, $·cbSlot32(SB)

DATA ·cbSlotPtrs+264(SB)/8, $·cbSlot33(SB)

DATA ·cbSlotPtrs+272(SB)/8, $·cbSlot34(SB)

DATA ·cbSlotPtrs+280(SB)/8, $·cbSlot35(SB)

DATA ·cbSlotPtrs+288(SB)/8, $·cbSlot36(SB)

DATA ·cbSlotPtrs+296(SB)/8, $·cbSlot37(SB)

DATA ·cbSlotPtrs+304(SB)/8, $·cbSlot38(SB)

DATA ·cbSlotPtrs+312(SB)/8, $·cbSlot39(SB)

DATA ·cbSlotPtrs+320(SB)/8, $·cbSlot40(SB)

DATA ·cbSlotPtrs+328(SB)/8, $·cbSlot41(SB)

DATA ·cbSlotPtrs+336(SB)/8, $·cbSlot42(SB)

DATA ·cbSlotPtrs+344(SB)/8, $·cbSlot43(SB)

DATA ·cbSlotPtrs+352(SB)/8, $·cbSlot44(SB)

DATA ·cbSlotPtrs+360(SB)/8, $·cbSlot45(SB)

DATA ·cbSlotPtrs+368(SB)/8, $·cbSlot46(SB)

DATA ·cbSlotPtrs+376(SB)/8, $·cbSlot47(SB)

DATA ·cbSlotPtrs+384(SB)/8, $·cbSlot48(SB)

DATA ·cbSlotPtrs+392(SB)/8, $·cbSlot49(SB)

DATA ·cbSlotPtrs+400(SB)/8, $·cbSlot50(SB)

DATA ·cbSlotPtrs+408(SB)/8, $·cbSlot51(SB)

DATA ·cbSlotPtrs+416(SB)/8, $·cbSlot52(SB)

DATA ·cbSlotPtrs+424(SB)/8, $·cbSlot53(SB)

DATA ·cbSlotPtrs+432(SB)/8, $·cbSlot54(SB)

DATA ·cbSlotPtrs+440(SB)/8, $·cbSlot55(SB)

DATA ·cbSlotPtrs+448(SB)/8, $·cbSlot56(SB)

DATA ·cbSlotPtrs+456(SB)/8, $·cbSlot57(SB)

DATA ·cbSlotPtrs+464(SB)/8, $·cbSlot58(SB)

DATA ·cbSlotPtrs+472(SB)/8, $·cbSlot59(SB)

DATA ·cbSlotPtrs+480(SB)/8, $·cbSlot60(SB)

DATA ·cbSlotPtrs+488(SB)/8, $·cbSlot61(SB)

DATA ·cbSlotPtrs+496(SB)/8, $·cbSlot62(SB)

DATA ·cbSlotPtrs+504(SB)/8, $·cbSlot63(SB)

GLOBL ·cbSlotPtrs(SB),RODATA,$512
