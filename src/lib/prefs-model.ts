export interface PreferenceValues {
  glass: string;
  tooltips: boolean;
  tooltipDelayMs: number;
  peakHoldMs: number;
  reductionBars: boolean;
  faderStepDb: number;
  seekSeconds: number;
  seekLargeSeconds: number;
  speedStep: number;
  restartAfterSeconds: number;
  defaultSnap: string;
  beatGrid: boolean;
  tempoStep: number;
  tempoStepLarge: number;
  librarySort: string;
  artwork: boolean;
  playOnLoad: boolean;
  checkUpdates: boolean;
}

export const FALLBACK_PREFERENCES: PreferenceValues = {
  glass: "full",
  tooltips: true,
  tooltipDelayMs: 450,
  peakHoldMs: 1200,
  reductionBars: true,
  faderStepDb: 0.5,
  seekSeconds: 5,
  seekLargeSeconds: 15,
  speedStep: 5,
  restartAfterSeconds: 3,
  defaultSnap: "beat",
  beatGrid: true,
  tempoStep: 1,
  tempoStepLarge: 5,
  librarySort: "added",
  artwork: true,
  playOnLoad: false,
  checkUpdates: true,
};
