# QueryLab design system

The entry page at `/` shows database pressure through one interactive recording. The lab at `/lab` keeps the measurement controls close to the evidence. Both use the same copper strand mark and typography. Shared configuration links still open the lab directly.

## Composition

Three browser sketches explored a copper stream, a serif notebook, and a blue request grid. The stream lets a visitor change the connection count and see late or dropped demand separate from successful responses. The grid indexed individual outcomes clearly but suggested a fixed collection of tiles. The notebook gave the headline priority over the experiment.

The entry page uses a large Space Grotesk headline, a Georgia italic emphasis and one full-width scene. Navigation recedes behind the experiment. On a narrow screen the illustration moves below the primary action. The workspace uses horizontal investigation tabs, a settings column, and one continuous evidence area with ruled sections. On phones the evidence follows the controls. Keep the only primary action visible in its own context.

## Visual language

Use near-black #0c0d10 for the canvas, chalk #f6f3eb for primary text, #b5b4b6 for secondary text and #34353b for dividers. Copper #ff925a highlights the active control and candidate path. Blue-grey #b4c3d4 distinguishes baseline measurements. Positive and adverse changes have signed numeric labels. Use Space Grotesk for controls and IBM Plex Mono for exact values, SQL, and axes. Both font files and their licenses ship in static/fonts. Use small radii for inputs, 4 and 8 px spacing increments and section borders in place of nested cards.

## Recording integrity

The landing illustration draws one filament for each of 96 arrivals from three paired trials. The recorded outcomes determine the exit groups. Their paths, glints and apparent speed are illustrative. Only the counts and labels convey measured quantities. The six selections come from docs/paced-evidence.json. TestLandingRecording checks each outcome in sequence against this source. The recording never submits a workload. Motion pauses off screen and can be stopped by the visitor. Reduced-motion preferences select the static rendering.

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


The [frontend design skill](https://github.com/anthropics/claude-plugins-official/blob/main/plugins/frontend-design/skills/frontend-design/SKILL.md), [Claude Cookbook](https://platform.claude.com/cookbook/coding-prompting-for-frontend-aesthetics), [Impeccable](https://impeccable.style/), [Taste Skill](https://tasteskill.dev/), and [product engineering guidance](https://github.com/Trystan-SA/product-engineer-skills) informed the prototype review. The strongest visual references were [Unkey](https://www.unkey.com/) for an asymmetric technical scene and [Resend](https://resend.com/) for type contrast.
