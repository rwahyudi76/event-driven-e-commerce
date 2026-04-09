# Design System Specification: The Observability Engine

## 1. Overview & Creative North Star
### Creative North Star: "The Kinetic Blueprint"
This design system moves beyond the "static dashboard" trope. It is a living, breathing architectural map of a microservices ecosystem. Inspired by high-fidelity technical schematics and cinematic head-up displays (HUDs), the system prioritizes **density without chaos**. 

We achieve a signature high-end feel by breaking the "bootstrap grid" through **intentional asymmetry** and **tonal depth**. The interface should feel like a precision instrument—stable, authoritative, and fast. By utilizing a "Low-Contrast, High-Detail" philosophy, we ensure that when an error occurs, it doesn't just appear on the screen; it commands the entire visual field.

---

## 2. Colors & Surface Philosophy
The palette is rooted in deep obsidians and cold slates to reduce eye strain during long-haul on-call shifts.

### The "No-Line" Rule
Traditional 1px solid borders are strictly prohibited for sectioning. They create visual noise in dense data environments. Instead, define boundaries through:
- **Background Shifts:** Use `surface_container_low` against `background` to imply containment.
- **Negative Space:** Rely on the `Spacing Scale` (specifically `4` and `5`) to create "gutters" of darkness that act as natural separators.

### Surface Hierarchy & Nesting
Treat the UI as a series of physical layers. Hierarchy is a function of "elevation" expressed through luminance, not shadows.
- **Base Level:** `surface` (#101419) – The desk.
- **Section Level:** `surface_container_low` (#181c21) – The primary workspace panels.
- **Component Level:** `surface_container_high` (#262a30) – Active cards or hovered states.
- **Glass & Gradient Rule:** For floating modals or "Hover-to-Zoom" metrics, use `surface_bright` at 60% opacity with a `backdrop-blur: 12px`. Apply a subtle linear gradient from `primary` to `primary_container` (at 10% opacity) to give the glass a "charged" technical feel.

---

## 3. Typography
The system uses a dual-font strategy to separate the "Interface" from the "Engine."

| Level | Token | Font | Size | Weight | Intent |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Display** | `display-sm` | Inter | 2.25rem | 700 | Global system health % |
| **Headline** | `headline-sm` | Inter | 1.5rem | 600 | Service names / Trace IDs |
| **Title** | `title-sm` | Inter | 1.0rem | 500 | Widget titles |
| **Body** | `body-md` | Inter | 0.875rem | 400 | Descriptions & Metadata |
| **Technical** | N/A | JetBrains Mono | 0.8125rem | 400 | Logs, JSON, Terminal outputs |

**Editorial Note:** Use `label-sm` (Inter, 0.6875rem) in uppercase with `letter-spacing: 0.05rem` for non-interactive metadata. This provides a "military-spec" aesthetic that balances the density of JetBrains Mono.

---

## 4. Elevation & Depth
### The Layering Principle
Depth is achieved by stacking `surface-container` tiers. A `surface_container_lowest` code block should sit inside a `surface_container_low` panel. This "recessed" look mimics an engraved interface, suggesting the data is "etched" into the system.

### Ambient Shadows
Shadows are rarely used. When required (e.g., a floating command palette), use:
- **Value:** `0px 24px 48px rgba(0, 0, 0, 0.5)`
- **Tint:** Incorporate a 4% `primary` tint into the shadow to maintain the "cool" technical temperature.

### The "Ghost Border" Fallback
If contrast testing fails, use a "Ghost Border": `outline_variant` at **15% opacity**. It should be felt, not seen.

---

## 5. Components

### Primary Trace Action (Button)
- **Shape:** `sm` (0.125rem) radius for a sharp, professional edge.
- **Color:** Background `primary_container`; Text `on_primary_container`.
- **Interaction:** On hover, apply a `0px 0px 12px` glow using the `primary` color.

### Status Micro-Indicators (Chips)
- **Concept:** No background fills. Use a `2px` solid dot of the status color (`secondary` for healthy, `error` for failure) next to the text.
- **Typography:** `label-md` JetBrains Mono.

### Technical Data Tables
- **Rule:** Forbid divider lines. Use `surface_container_low` for even rows and `surface` for odd rows to create "Zebra" striping that is felt through tonal shift rather than hard lines.
- **Spacing:** Use spacing `2` for vertical cell padding to maximize data density.

### Real-Time Telemetry Cards
- **Structure:** `surface_container_lowest` base. 
- **Header:** `title-sm` left-aligned, with a sparkline right-aligned.
- **Border:** Use a `2px` top-accent border using the `primary_fixed_dim` token to signify "active" monitoring.

### Trace Timeline (Unique Component)
- A vertical "thread" using `outline_variant` at 20% opacity. 
- Events are marked by `primary` squares. 
- Failure nodes expand into a `surface_variant` container with a `tertiary_fixed_variant` left-edge accent.

---

## 6. Do's and Don'ts

### Do
- **Do** lean into high density. Users of this system are experts; they value information velocity over "white space."
- **Do** use JetBrains Mono for any data that is machine-generated.
- **Do** use `secondary_container` for "Healthy" status as it provides a sophisticated emerald tone rather than a jarring neon green.

### Don't
- **Don't** use rounded corners above `md` (0.375rem). Soft curves undermine the "technical" precision of the brand.
- **Don't** use pure white (#FFFFFF) for text. Use `on_surface_variant` to keep the interface "low-light" and professional.
- **Don't** use standard tooltips. Use "Technical Overlays" that utilize `backdrop-blur` and `surface_bright` tokens to maintain the layered glass aesthetic.