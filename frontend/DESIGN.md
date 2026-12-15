# Praxis Monitoring 前端设计契约

## Identity

Praxis Monitoring 的视觉承诺是“高压场景下的安静证据台”：故障结论、业务影响、容量余量和收敛状态优先于装饰与原始遥测。证据来自 Praxis Console 既有壳、Verdent Enterprise Console 参考、Domainry Monitoring 类型合同，以及 Grafana/Prometheus/SRE 官方工作流。

属性为克制、精确、高密度、证据优先；非目标是深色 NOC 大屏、霓虹、卡片墙、重阴影、巨大数字占据首屏、从上到下平铺列表与表单、复制 Grafana Explore。

## Color roles

- Canvas `#F7F8FA`；Surface `#FFFFFF`；Subtle surface `#FAFBFC`；Elevated surface `#FFFFFF`。
- Text `#17191C`；Secondary `#62676F`；Muted `#8B919A`。
- Divider `#E1E4E8`；Strong divider `#CBD0D7`。
- Primary action/selection `#315FB5`；Hover `#264D96`；Focus `#78A0EA`。
- Success `#17734A`；Warning `#965A0B`；Danger `#AD342D`；Information `#2E5188`；Unknown `#62676F`。
- Charts use ordered roles: blue `#4F6FAF`, cyan `#3D8292`, violet `#7765A8`, amber `#B9771E`, red `#B94B45`. Series color never replaces labels, units, or status text.

Action blue only marks interactive emphasis. Red is reserved for firing/failed/destructive states. Amber marks warning, recovering, or stale. Unknown is neutral gray, never green.

## Typography

- UI: `Inter, -apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", "Hiragino Sans", "Yu Gothic UI", "Microsoft YaHei", sans-serif`.
- IDs, timestamps, rates and values: `"SFMono-Regular", Consolas, ui-monospace, monospace` with tabular figures.
- Page title 28/34/680; incident headline 20/28/670; section 15/22/650; body 14/21/400; label 12/18/650; metadata 11/17/500.
- English, Chinese and Japanese may wrap naturally. IDs use `overflow-wrap:anywhere`; never hide security-relevant values behind hover-only UI.

## Geometry and rhythm

- Spacing scale: 4, 8, 12, 16, 20, 24, 28, 32.
- Desktop controls at least 36px; mobile touch targets at least 44px.
- Radius: input/button 7px, panel/dialog 10px, badge only 999px.
- Borders are 1px. Shadow belongs only to Dialog, Drawer, Popover and transient overlay.
- Icons are 15/17/19px, line-based, and supplement text rather than replace it.

## Layout and responsiveness

- Module renders only inside Console content; it does not recreate sidebar, topbar, tenant switcher, search, or account menu.
- Desktop maximum content width is 1600px with 28px gutter and a 12-column operational grid.
- Overview: conclusion/incident rail (8/4 columns), capacity horizon/dependency evidence (7/5), then a full-width operator timeline.
- `<1100px`: two-column sections become a single priority sequence, with active incident and unknown signals before charts.
- `<760px`: tables become field-labelled rows; Drawer becomes full-width Sheet; dialogs use viewport width minus 24px.
- Responsive behavior reprioritizes content. It does not simply scale the desktop dashboard.

## Component contracts

- Tailwind is build-time only with preflight disabled; production uses `.pm-*` semantic classes and cannot affect Console globals.
- Overview is not a card grid. One boundary owns each semantic region; child metrics use alignment and dividers, not nested bordered cards.
- Tabs, filters, badges and buttons have distinct shapes and states. Filters are not action pills.
- Tables use TanStack Table with compact density, visible units, sorting and column visibility. Row details open a right Drawer.
- ECharts is limited to trends, burn rate and capacity horizon where a chart improves comparison. It does not render single numbers or decorative donuts.
- Alert acknowledgement, notes, maintenance windows and control confirmation always use Dialog/AlertDialog. No management form is placed below a list.
- Each page has at most one primary action. Destructive or high-risk recovery requires a separate confirmation step.
- Loading, empty, unavailable, stale, denied, conflict, firing, recovering and resolved are distinct text-labelled states.
- Server responses are strict-whitelist decoded; stable error codes map to localized safe messages.

## Motion and accessibility

- Feedback uses 120–180ms opacity/short translate. `prefers-reduced-motion` disables non-essential motion.
- Focus rings are at least 3px and never clipped. Keyboard order follows task priority.
- State never relies on color alone. Charts have text summaries and tables.
- Radix Dialog supplies focus trap, Escape behavior, `aria-modal`, labelled descriptions and focus restoration.

## Console integration

One task heading and observation time per view. The overview uses a full-width conclusion and counts, adjacent diagnosis and dependencies, then ranked capacity utilization. Detailed signal lists share search, status filtering, pagination and field labels on narrow screens. No successful SLO verdict without a measured success rate and an objective. Use the console's 24px heading and 12px minimum metadata. The trace form and maintenance dialogs validate their date ranges and retain entered values on errors.
