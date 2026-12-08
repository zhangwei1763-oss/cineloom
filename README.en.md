# CineLoom（影织工坊）

[简体中文](README.md) | [English](README.en.md)

**Weave ideas, assets, storyboards and finished videos into one canvas.**

CineLoom is a local-first multimodal video creation workspace for short films, short dramas, product showcases and commerce content. Its visual canvas and built-in creative assistant connect text, images, video, voiceovers and reusable skills into a workflow from an initial idea to an exported MP4.

## Core features

- **Canvas-based multimodal creation**: organize text, image, video and audio nodes, connect references with generated results, and manage storyboards, image grids and variations.
- **Built-in creative assistant**: discuss ideas in the context of your project, plan steps and invoke skills with per-step confirmation, automatic execution or one-click production.
- **One-click production**: use configured models and skills to progress through storyboards, prompts, asset generation and video assembly. Results and processing time depend on the models, service availability and source material.
- **Local Muse / IndexTTS**: configure local Muse video generation and IndexTTS voice synthesis under Settings → Local Services. Service directories, Python environments, model weights and any required accounts must be prepared separately.
- **First-person commerce skills**: the built-in first-person product showcase skill uses reference videos, product images and approved selling points to plan shots and narration. Source packages also cover commerce video replication, drama commerce and TikTok UGC workflows.
- **Canvas audio/video merging and MP4 export**: arrange canvas assets on a timeline, combine video with narration, manage original audio, preview and export MP4.
- **Flexible model connections**: configure custom model providers. On macOS, one-click connections support locally installed and authenticated Codex / Gemini tools; the Gemini bridge requires Antigravity.
- **Local projects and assets**: keep projects, canvases, resources and task history in a local workspace for ongoing editing and reuse.

## Quick start

### Build the desktop app from source

Install Go **1.26 or newer**, Bun (repository-declared version **1.4.2**) and the system build dependencies required by Wails v2. The following example targets macOS:

```sh
git clone https://github.com/zhangwei1763-oss/cineloom.git
cd cineloom
(cd web && bun install --frozen-lockfile)
(cd agent-host && bun install --frozen-lockfile)
cd backend/cmd/desktop
go run github.com/wailsapp/wails/v2/cmd/wails@v2.16.0 build -clean -m -nosyncgomod
```

The macOS app is written to `backend/cmd/desktop/build/bin/CineLoom.app`. Other systems require their native build toolchains; these commands are not a cross-platform installer download procedure.

### Create your first canvas

1. Open CineLoom, enter the local workspace and create a canvas.
2. Configure available providers and models in Model Configuration. Set up a text or multimodal model for the assistant.
3. For local generation, configure Muse / IndexTTS under Settings → Local Services and verify service availability.
4. Import reference videos, product images and other assets, then describe your goal to the assistant. Review the storyboard and narration with per-step confirmation before enabling one-click production if desired.
5. Arrange generated assets on the timeline, merge audio and video, and export MP4.

The repository includes no model weights, working accounts or default API keys. The desktop workspace needs no registration or login, but connected model services may require credentials and charge for usage. One-click production does not waive provider fees.

## Local services and skills

See [Local models and skills](docs/cineloom-local-integrations.md) for service configuration, Codex / Gemini connections and skill installation. Skill sources live in `packages/cineloom-skills/` and can be packaged for private installation as documented. Avoid installing duplicate copies of built-in skills.

Muse service sources live in `services/muse2api/`. Create a separate Python virtual environment, install the service dependencies, and enter its directory and interpreter in local service settings. IndexTTS likewise needs a separately prepared environment and model weights; cloning this repository alone does not configure it.

## Project layout

| Directory | Purpose |
| --- | --- |
| `web/` | React / TypeScript canvas, timeline and workspace UI |
| `backend/` | Go local API, SQLite persistence and desktop entry point |
| `agent-host/` | Built-in creative assistant runtime |
| `plugin-packages/` | Model protocols and creative capability plugins |
| `packages/cineloom-skills/` | CineLoom creative skill sources |
| `services/` | Companion local service sources |

## Data, security and licensing

- Local-first does not mean fully offline. External model calls send prompts and required assets to the configured provider; review its privacy and billing terms first.
- Do not expose local service ports or commit real keys, cookies, accounts, databases, generated media or virtual environments.
- Quit the app before backing up or migrating the entire workspace data directory. Copying source code alone does not restore local creative data.
- Use, modification and redistribution are governed by [LICENSE](LICENSE), [NOTICE](NOTICE) and [third-party notices](THIRD_PARTY_NOTICES.md). This overview does not replace existing license or copyright notices.

## Acknowledgments and attribution

CineLoom references and draws on **BeefTV** and **muse2api**. We thank their contributors and retain the applicable licenses, copyrights and third-party notices in the repository. This project is not an official release or endorsement of either project.
