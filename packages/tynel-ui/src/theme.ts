// Tynel Design System — 响应式明暗主题系统（Graphite Obsidian 暗色 / Alabaster Porcelain 亮色，零 any、零 as）
import type { Signal } from "./signal.ts";
import { createNumberSignal } from "./signal.ts";
import { rgba } from "./builder.ts";

// 主题模式常量
export const THEME_DARK = 0;
export const THEME_LIGHT = 1;

// Badge 语义色调常量
export const BADGE_NEUTRAL = 0;
export const BADGE_ACCENT = 1;
export const BADGE_SUCCESS = 2;
export const BADGE_WARNING = 3;

// 向后兼容的默认暗色静态令牌（Graphite Obsidian + Precision Cobalt）
export const TYNEL_BG_CANVAS = rgba(10, 12, 16, 255);
export const TYNEL_BG_SURFACE = rgba(16, 19, 26, 255);
export const TYNEL_BG_CARD = rgba(21, 25, 34, 255);
export const TYNEL_BG_ELEVATED = rgba(28, 33, 45, 255);
export const TYNEL_BG_INSET = rgba(13, 16, 23, 255);

export const TYNEL_BORDER_SUBTLE = rgba(36, 42, 56, 255);
export const TYNEL_BORDER_DEFAULT = rgba(51, 61, 82, 255);
export const TYNEL_BORDER_STRONG = rgba(74, 88, 115, 255);

export const TYNEL_ACCENT = rgba(59, 130, 246, 255);
export const TYNEL_ACCENT_HOVER = rgba(96, 165, 250, 255);
export const TYNEL_ACCENT_ACTIVE = rgba(37, 99, 235, 255);
export const TYNEL_ACCENT_SOFT = rgba(30, 58, 138, 120);
export const TYNEL_ACCENT_TEXT = rgba(147, 197, 253, 255);

export const TYNEL_SUCCESS = rgba(34, 197, 94, 255);
export const TYNEL_SUCCESS_SOFT = rgba(20, 83, 45, 130);
export const TYNEL_SUCCESS_TEXT = rgba(134, 239, 172, 255);

export const TYNEL_WARNING = rgba(245, 158, 11, 255);
export const TYNEL_WARNING_SOFT = rgba(120, 53, 15, 130);
export const TYNEL_WARNING_TEXT = rgba(253, 230, 138, 255);

export const TYNEL_DANGER = rgba(244, 63, 94, 255);
export const TYNEL_DANGER_SOFT = rgba(136, 19, 55, 130);
export const TYNEL_DANGER_TEXT = rgba(253, 164, 175, 255);

export const TYNEL_TEXT_PRIMARY = rgba(248, 250, 252, 255);
export const TYNEL_TEXT_SECONDARY = rgba(148, 163, 184, 255);
export const TYNEL_TEXT_MUTED = rgba(100, 116, 139, 255);

export const TYNEL_SHADOW_CARD = rgba(0, 0, 0, 110);
export const TYNEL_SHADOW_OVERLAY = rgba(0, 0, 0, 165);

// 交互控件子色板（按钮、轨道、焦点环）
export class ThemeControls {
  btnPrimaryBg: number;
  btnPrimaryHover: number;
  btnPrimaryActive: number;
  btnSecondaryBg: number;
  btnSecondaryHover: number;
  btnSecondaryActive: number;
  btnSecondaryBorder: number;
  focusRing: number;
  controlTrackOff: number;
  controlKnob: number;

  constructor(
    btnPrimaryBg: number,
    btnPrimaryHover: number,
    btnPrimaryActive: number,
    btnSecondaryBg: number,
    btnSecondaryHover: number,
    btnSecondaryActive: number,
    btnSecondaryBorder: number,
    focusRing: number,
    controlTrackOff: number,
    controlKnob: number
  ) {
    this.btnPrimaryBg = btnPrimaryBg;
    this.btnPrimaryHover = btnPrimaryHover;
    this.btnPrimaryActive = btnPrimaryActive;
    this.btnSecondaryBg = btnSecondaryBg;
    this.btnSecondaryHover = btnSecondaryHover;
    this.btnSecondaryActive = btnSecondaryActive;
    this.btnSecondaryBorder = btnSecondaryBorder;
    this.focusRing = focusRing;
    this.controlTrackOff = controlTrackOff;
    this.controlKnob = controlKnob;
  }
}

// 完整语义色板类（核心表面、边框、强调色、语义色、文本与阴影）
export class ThemePalette {
  mode: number;
  name: string;

  bgCanvas: number;
  bgSurface: number;
  bgCard: number;
  bgElevated: number;
  bgInset: number;
  bgHoverSubtle: number;
  bgOverlayBackdrop: number;

  borderSubtle: number;
  borderDefault: number;
  borderStrong: number;

  accent: number;
  accentHover: number;
  accentActive: number;
  accentSoft: number;
  accentText: number;
  accentBorder: number;

  success: number;
  successSoft: number;
  successText: number;

  warning: number;
  warningSoft: number;
  warningText: number;

  textPrimary: number;
  textSecondary: number;
  textMuted: number;
  textOnAccent: number;

  shadowCard: number;
  shadowOverlay: number;
  controls: ThemeControls;

  constructor(
    mode: number,
    name: string,
    bgCanvas: number,
    bgSurface: number,
    bgCard: number,
    bgElevated: number,
    bgInset: number,
    bgHoverSubtle: number,
    bgOverlayBackdrop: number,
    borderSubtle: number,
    borderDefault: number,
    borderStrong: number,
    accent: number,
    accentHover: number,
    accentActive: number,
    accentSoft: number,
    accentText: number,
    accentBorder: number,
    success: number,
    successSoft: number,
    successText: number,
    warning: number,
    warningSoft: number,
    warningText: number,
    textPrimary: number,
    textSecondary: number,
    textMuted: number,
    textOnAccent: number,
    shadowCard: number,
    shadowOverlay: number,
    controls: ThemeControls
  ) {
    this.mode = mode;
    this.name = name;
    this.bgCanvas = bgCanvas;
    this.bgSurface = bgSurface;
    this.bgCard = bgCard;
    this.bgElevated = bgElevated;
    this.bgInset = bgInset;
    this.bgHoverSubtle = bgHoverSubtle;
    this.bgOverlayBackdrop = bgOverlayBackdrop;
    this.borderSubtle = borderSubtle;
    this.borderDefault = borderDefault;
    this.borderStrong = borderStrong;
    this.accent = accent;
    this.accentHover = accentHover;
    this.accentActive = accentActive;
    this.accentSoft = accentSoft;
    this.accentText = accentText;
    this.accentBorder = accentBorder;
    this.success = success;
    this.successSoft = successSoft;
    this.successText = successText;
    this.warning = warning;
    this.warningSoft = warningSoft;
    this.warningText = warningText;
    this.textPrimary = textPrimary;
    this.textSecondary = textSecondary;
    this.textMuted = textMuted;
    this.textOnAccent = textOnAccent;
    this.shadowCard = shadowCard;
    this.shadowOverlay = shadowOverlay;
    this.controls = controls;
  }
}

const DARK_CONTROLS = new ThemeControls(
  rgba(37, 99, 235, 255),     // btnPrimaryBg
  rgba(59, 130, 246, 255),    // btnPrimaryHover
  rgba(29, 78, 216, 255),     // btnPrimaryActive
  rgba(40, 47, 61, 255),      // btnSecondaryBg
  rgba(54, 63, 82, 255),      // btnSecondaryHover
  rgba(31, 37, 49, 255),      // btnSecondaryActive
  rgba(74, 86, 108, 255),     // btnSecondaryBorder
  rgba(147, 197, 253, 255),   // focusRing
  rgba(64, 76, 98, 255),      // controlTrackOff
  rgba(248, 250, 252, 255)    // controlKnob
);

const LIGHT_CONTROLS = new ThemeControls(
  rgba(37, 99, 235, 255),     // btnPrimaryBg
  rgba(29, 78, 216, 255),     // btnPrimaryHover
  rgba(30, 64, 175, 255),     // btnPrimaryActive
  rgba(241, 245, 249, 255),   // btnSecondaryBg
  rgba(226, 232, 240, 255),   // btnSecondaryHover
  rgba(203, 213, 225, 255),   // btnSecondaryActive
  rgba(203, 213, 225, 255),   // btnSecondaryBorder
  rgba(59, 130, 246, 255),    // focusRing
  rgba(203, 213, 225, 255),   // controlTrackOff
  rgba(255, 255, 255, 255)    // controlKnob
);

// 暗色主题：Graphite Obsidian + Precision Cobalt
export const DARK_THEME = new ThemePalette(
  THEME_DARK,
  "Graphite Obsidian",
  rgba(10, 12, 16, 255),      // bgCanvas
  rgba(16, 19, 26, 255),      // bgSurface
  rgba(21, 25, 34, 255),      // bgCard
  rgba(28, 33, 45, 255),      // bgElevated
  rgba(13, 16, 23, 255),      // bgInset
  rgba(24, 29, 40, 255),      // bgHoverSubtle
  rgba(0, 0, 0, 150),         // bgOverlayBackdrop
  rgba(36, 42, 56, 255),      // borderSubtle
  rgba(51, 61, 82, 255),      // borderDefault
  rgba(74, 88, 115, 255),     // borderStrong
  rgba(59, 130, 246, 255),    // accent
  rgba(96, 165, 250, 255),    // accentHover
  rgba(37, 99, 235, 255),     // accentActive
  rgba(30, 58, 138, 120),     // accentSoft
  rgba(147, 197, 253, 255),   // accentText
  rgba(59, 130, 246, 135),    // accentBorder
  rgba(34, 197, 94, 255),     // success
  rgba(20, 83, 45, 130),      // successSoft
  rgba(134, 239, 172, 255),   // successText
  rgba(245, 158, 11, 255),    // warning
  rgba(120, 53, 15, 130),     // warningSoft
  rgba(253, 230, 138, 255),   // warningText
  rgba(248, 250, 252, 255),   // textPrimary
  rgba(148, 163, 184, 255),   // textSecondary
  rgba(100, 116, 139, 255),   // textMuted
  rgba(255, 255, 255, 255),   // textOnAccent
  rgba(0, 0, 0, 110),         // shadowCard
  rgba(0, 0, 0, 170),         // shadowOverlay
  DARK_CONTROLS
);

// 亮色主题：Alabaster Porcelain + Precision Cobalt
export const LIGHT_THEME = new ThemePalette(
  THEME_LIGHT,
  "Alabaster Porcelain",
  rgba(243, 246, 250, 255),   // bgCanvas
  rgba(250, 251, 253, 255),   // bgSurface
  rgba(255, 255, 255, 255),   // bgCard
  rgba(241, 245, 249, 255),   // bgElevated
  rgba(232, 238, 246, 255),   // bgInset
  rgba(226, 232, 240, 255),   // bgHoverSubtle
  rgba(15, 23, 42, 90),       // bgOverlayBackdrop
  rgba(226, 232, 240, 255),   // borderSubtle
  rgba(203, 213, 225, 255),   // borderDefault
  rgba(148, 163, 184, 255),   // borderStrong
  rgba(37, 99, 235, 255),     // accent
  rgba(29, 78, 216, 255),     // accentHover
  rgba(30, 64, 175, 255),     // accentActive
  rgba(219, 234, 254, 255),   // accentSoft
  rgba(29, 78, 216, 255),     // accentText
  rgba(147, 197, 253, 255),   // accentBorder
  rgba(22, 163, 74, 255),     // success
  rgba(220, 252, 231, 255),   // successSoft
  rgba(21, 128, 61, 255),     // successText
  rgba(217, 119, 6, 255),     // warning
  rgba(254, 243, 199, 255),   // warningSoft
  rgba(180, 83, 9, 255),      // warningText
  rgba(15, 23, 42, 255),      // textPrimary
  rgba(71, 85, 105, 255),     // textSecondary
  rgba(100, 116, 139, 255),   // textMuted
  rgba(255, 255, 255, 255),   // textOnAccent
  rgba(15, 23, 42, 24),       // shadowCard
  rgba(15, 23, 42, 55),       // shadowOverlay
  LIGHT_CONTROLS
);

// 响应式全局主题管理器（无模块级 let）
class ThemeStore {
  mode: Signal<number>;

  constructor() {
    this.mode = createNumberSignal(THEME_DARK);
  }
}

const themeStore = new ThemeStore();

export function getThemeModeSignal(): Signal<number> {
  return themeStore.mode;
}

export function getThemeMode(): number {
  return themeStore.mode.get();
}

export function peekThemeMode(): number {
  return themeStore.mode.peek();
}

export function isDarkTheme(): boolean {
  return themeStore.mode.get() === THEME_DARK;
}

export function getTheme(): ThemePalette {
  return themeStore.mode.get() === THEME_LIGHT ? LIGHT_THEME : DARK_THEME;
}

export function peekTheme(): ThemePalette {
  return themeStore.mode.peek() === THEME_LIGHT ? LIGHT_THEME : DARK_THEME;
}

export function setThemeMode(mode: number): void {
  const normalized = mode === THEME_LIGHT ? THEME_LIGHT : THEME_DARK;
  themeStore.mode.set(normalized);
}

export function toggleThemeMode(): void {
  const next = themeStore.mode.peek() === THEME_DARK ? THEME_LIGHT : THEME_DARK;
  themeStore.mode.set(next);
}
