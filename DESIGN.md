# QueryLab design system

QueryLab is a database workbench. Keep experiment selection, run settings and evidence in distinct regions. A stable navigation rail and settings column support repeated changes without losing the comparison. A notebook layout was considered for reading a single finished report. Its evidence-first headings and provenance cues suit History and exports, while the workbench is better for repeated configuration and execution.

## Visual language

| Token | Value | Role |
| --- | --- | --- |
| Ink | #172822 | Primary text |
| Muted | #52665d | Secondary text, axes |
| Paper | #f1f5f0 | Workspace background |
| Surface | #ffffff | Evidence and controls |
| Line | #d4dfd8 | Rules and dividers |
| Rail | #142520 | Investigation navigation |
| Accent | #136047 | Primary actions, focus family |
| Baseline | #52627c | Baseline series, dashed for line charts |
| Candidate | #087551 | Candidate series, solid for line charts |
| Warning | #8b4516 | Cost increases, errors, and missed work where applicable |

Use system sans-serif for the interface and system monospace for code, shortcuts, axes, and exact values. Tabular numerals align comparison tables. Use 4 and 8 px as the base spacing increments. Use thin borders and small radii. Give the output column the extra width and collapse settings above evidence on phones. Keep secondary actions quiet and keyboard focus visible. Preserve the engine label at all sizes.

## Interaction

Keep parameter controls together and use one primary run action. Ctrl+Enter or Cmd+Enter runs the active investigation. Make the next action clear before execution. During execution expose cancellation and preserve the previous report until a new one succeeds. Cancellation stops waiting for the HTTP response and propagates request cancellation to the Go handler. Error messages explain the visible evidence state. History uses a named modal drawer and retains the distinction between settings links, verified fresh runs, and imported measurements.

## Evidence

Use paired columns and common scales for like quantities. Label units, mark synthetic workloads, disclose medians and instrumentation limits, and provide raw measurements. The read chart keeps paired trial values keyboard-inspectable. The transaction timeline uses elapsed time, exact recorded markers, and explicit session labels. Expandable execution plans keep tree relationships and distinguish inclusive metrics from operator-exclusive work. The pool view separates deadline outcomes from survivor latencies and shows exact counts alongside proportional marks.

Use text, line patterns, or position alongside color. Respect reduced motion. Use native controls, focus indicators, named dialogs and readable responsive layouts. Put important conclusions before optional details. Avoid fake metrics, decorative gradients, glass effects, pill badges for ordinary labels, deeply nested panels, and motion that interferes with measurement.

## References

- [Figma workspace navigation](https://help.figma.com/hc/en-us/articles/360039831974-Explore-the-navigation-bar-and-left-sidebar) and [Linear display options](https://linear.app/docs/display-options) informed stable navigation and contextual controls.
- [Raycast actions](https://manual.raycast.com/action-panel), [Stripe Dashboard basics](https://docs.stripe.com/dashboard/basics), and [Geist](https://vercel.com/geist/introduction) informed discoverable shortcuts and semantic controls.
- [Grafana dashboard guidance](https://grafana.com/docs/grafana/latest/visualizations/dashboards/build-dashboards/best-practices/), [Datadog timeseries](https://docs.datadoghq.com/dashboards/widgets/timeseries/), and [Observable Plot interactions](https://observablehq.com/plot/features/interactions) informed chart scale, labels and point inspection.
- [Supabase Inspect](https://supabase.com/docs/guides/observability/inspect), [Railway project basics](https://docs.railway.com/platform/the-basics), and [PostHog breakdowns](https://posthog.com/docs/product-analytics/trends/breakdowns) informed the separation of workspace context, summaries and deeper evidence.
- [Mobbin](https://mobbin.com/), [Layers](https://layers.to/), [21st.dev](https://21st.dev/), and [StyleKit](https://www.stylekit.top/en/avoid-ai-slop) provided pattern references and constraints. QueryLab uses its own layout, assets and locally available system fonts.
