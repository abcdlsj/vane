// Centralized kubai-icons-react exports (line style) — zero non-kubai UI icon libraries.
export { default as ActivityIcon } from 'kubai-icons-react/line/icons/activity'
export { default as ArrowRightIcon } from 'kubai-icons-react/line/icons/arrow-right'
export { default as ArrowUpRightIcon } from 'kubai-icons-react/line/icons/arrow-up-right'
export { default as BuildingOfficeIcon } from 'kubai-icons-react/line/icons/building-office'
export { default as CheckIcon } from 'kubai-icons-react/line/icons/check'
export { default as ChevronDownIcon } from 'kubai-icons-react/line/icons/chevron-down'
export { default as ChevronRightIcon } from 'kubai-icons-react/line/icons/chevron-right'
export { default as CircleAlertIcon } from 'kubai-icons-react/line/icons/circle-alert'
export { default as CircleCheckIcon } from 'kubai-icons-react/line/icons/circle-check'
export { default as ClockIcon } from 'kubai-icons-react/line/icons/clock'
export { default as CompassIcon } from 'kubai-icons-react/line/icons/compass'
export { default as CopyIcon } from 'kubai-icons-react/line/icons/copy'
export { default as FileCodeIcon } from 'kubai-icons-react/line/icons/file-code'
export { default as FileDiffIcon } from 'kubai-icons-react/line/icons/file-diff'
export { default as GlobeIcon } from 'kubai-icons-react/line/icons/globe'
export { default as HistoryIcon } from 'kubai-icons-react/line/icons/history'
export { default as HomeIcon } from 'kubai-icons-react/line/icons/home'
export { default as LayersIcon } from 'kubai-icons-react/line/icons/layers'
export { default as MoonIcon } from 'kubai-icons-react/line/icons/moon'
export { default as NetworkIcon } from 'kubai-icons-react/line/icons/network'
export { default as PlayIcon } from 'kubai-icons-react/line/icons/play'
export { default as PowerIcon } from 'kubai-icons-react/line/icons/power'
export { default as RadarIcon } from 'kubai-icons-react/line/icons/radar'
export { default as RotateCcwIcon } from 'kubai-icons-react/line/icons/rotate-ccw'
export { default as RotateCwIcon } from 'kubai-icons-react/line/icons/rotate-cw'
export { default as RouteIcon } from 'kubai-icons-react/line/icons/route'
export { default as RouterIcon } from 'kubai-icons-react/line/icons/router'
export { default as SearchIcon } from 'kubai-icons-react/line/icons/search'
export { default as ServerIcon } from 'kubai-icons-react/line/icons/server'
export { default as SettingsIcon } from 'kubai-icons-react/line/icons/settings'
export { default as ShieldAlertIcon } from 'kubai-icons-react/line/icons/shield-alert'
export { default as ShieldCheckIcon } from 'kubai-icons-react/line/icons/shield-check'
export { default as SlidersIcon } from 'kubai-icons-react/line/icons/sliders'
export { default as SunIcon } from 'kubai-icons-react/line/icons/sun'
export { default as SunMoonIcon } from 'kubai-icons-react/line/icons/sun-moon'
export { default as TerminalIcon } from 'kubai-icons-react/line/icons/terminal'
export { default as TriangleAlertIcon } from 'kubai-icons-react/line/icons/triangle-alert'
export { default as WifiIcon } from 'kubai-icons-react/line/icons/wifi'
export { default as XIcon } from 'kubai-icons-react/line/icons/x'
export { default as ZapIcon } from 'kubai-icons-react/line/icons/zap'

import React from 'react'

// Signature 3x3 dot-matrix Tailscale mesh emblem
export const TailscaleMeshIcon: React.FC<{ size?: number; className?: string }> = ({
  size = 14,
  className,
}) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 16 16"
    fill="currentColor"
    className={className}
    aria-hidden="true"
  >
    {/* Top row (dimmed) */}
    <circle cx="3.2" cy="3.2" r="1.45" opacity="0.32" />
    <circle cx="8" cy="3.2" r="1.45" opacity="0.32" />
    <circle cx="12.8" cy="3.2" r="1.45" opacity="0.32" />
    {/* Middle row (active mesh bar) */}
    <circle cx="3.2" cy="8" r="1.5" opacity="1" />
    <circle cx="8" cy="8" r="1.5" opacity="1" />
    <circle cx="12.8" cy="8" r="1.5" opacity="1" />
    {/* Bottom row (center anchor) */}
    <circle cx="3.2" cy="12.8" r="1.45" opacity="0.32" />
    <circle cx="8" cy="12.8" r="1.5" opacity="1" />
    <circle cx="12.8" cy="12.8" r="1.45" opacity="0.32" />
  </svg>
)
