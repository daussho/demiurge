# Demiurge — MVP UI reference

Use the [interactive terracotta preview](docs/demiurge-terracotta-preview.html) as the visual reference. It shows the palette in context and exports the selected theme's CSS custom properties with component examples.

## Implementation

- **React + TypeScript + Vite** with plain CSS. Use CSS custom properties; no SCSS, Tailwind, or component library for the MVP.
- Define all application color values in `web/src/theme.css`. Components consume named tokens by role. The preview is a design reference, not an application dependency.
- Build reusable React components in `web/src/components/` for shared controls and patterns, such as buttons, form fields, badges, dialogs, task cards, and layout elements. Reuse them across screens so appearance, interaction, and accessibility remain consistent; extend a shared component rather than copying its styles or behavior.
- Keep component styles tied to semantic tokens in `theme.css`; avoid introducing component-specific hardcoded color values. Add variants only for distinct, reusable roles or states.
- Use a compact, keyboard-friendly light theme. Render visible focus with a 2 px outline and 3 px offset. Use text labels alongside status colors.

## Terracotta palette

**Classic Clay** is the working default, matching the preview. The other shades are design alternatives; the MVP does not require a theme switcher.

| Palette | Primary | Hover | Pressed | Active background |
| --- | --- | --- | --- | --- |
| Classic Clay | `#A84E36` | `#913E2B` | `#793324` | `#F7E7E0` |
| Burnt Sienna | `#B84E2C` | `#A03E20` | `#863319` | `#FDF4EE` |
| Dusty Rosewood | `#9C514C` | `#87413D` | `#713532` | `#F5E6E5` |
| Red Earth | `#823F30` | `#703326` | `#5C2A20` | `#F2E5DF` |

Use `--primary`, `--primary-hover`, and `--primary-pressed` for the main button, `--on-primary` for text/icons over the button, `--wash` for selected navigation, and `--focus` for keyboard focus. Terracotta also marks the selected card and links.

Use the preview's shared tokens for surfaces (`--canvas`, `--paper`, `--board`, `--column`), text (`--ink`, `--muted`), and borders (`--line` for decorative dividers, `--control-border` for inputs and controls). Maintain at least **4.5:1** contrast for normal text and **3:1** for control boundaries against adjacent surfaces.

Status colors are independent of the primary. Use the matching `-ink` and `-bg` pair from the preview: blue for Running, amber for Needs Action, purple for Needs Review, sand for On Hold, green for Completed, and red for errors. Todo, Idle, Unknown, and Cancelled use neutral colors with distinct text labels.

## Screens and behavior

| Screen | MVP behavior |
| --- | --- |
| Home | Aggregate active tasks, attention, and review across workspaces |
| Workspace | Compact Kanban, project filter, title-only Quick Capture, and manual lifecycle controls |
| Task detail | Editable metadata, checkpoint and next step, session status, activity, and external OpenCode viewer |
| Settings | OpenCode connection, optional decision model and debounce, and local access settings |

Show session runtime separately from the task's lifecycle. Needs Action and Needs Review are derived board columns; user lifecycle controls remain explicit. Holding or completing a task while its session is running leaves that runtime visible and offers an explicit abort action.
