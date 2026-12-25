# 5. Reuse specialist controls, content rendering and metrics libraries

Accepted on 2026-12-24.

| Packages | Decision and consequence |
| --- | --- |
| downshift | Keep keyboard and selection behavior for dataset lookup. A native select cannot search a remote catalog as the user types. |
| react-uid | Preserve list identity in forms and panels whose records do not yet have database IDs. Prefer domain IDs where available. |
| lodash | Preserve grouping, stable sorting, nested property lookup and string conversion used in filters and forms. Prefer native functions for new simple transformations. |
| date-fns | Keep existing activity, report and date range formats. Import only the formatters and date arithmetic that are needed. |
| d3-scale and d3-scale-chromatic | Keep the existing SVG metric scales and palettes without adding a full charting framework. |
| react-markdown and remark-gfm | Render existing Markdown and GitHub-style tables. Use custom link and heading components. Treat catalog HTML as text so it cannot inject markup. |
| js-yaml | Serialize configuration and activity details for download and inspection. |
| react-syntax-highlighter | Use the light Prism entry with only YAML registered. The full grammar collection increased download size for configuration pages. |

All direct package choices are recorded here or in the earlier frontend decisions. Transitive versions are pinned in package-lock.json. Review any newly introduced direct import when changing the lockfile.
