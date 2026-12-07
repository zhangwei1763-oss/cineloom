# CineLoom

CineLoom is a locally modified desktop video-creation workspace based on [BeefTV](https://github.com/glanderness/BeefTV), not an official BeefTV release or endorsement. The source snapshot is based on upstream commit `5b748ef`.

Local changes include the CineLoom desktop branding, Muse and IndexTTS integrations, local Codex and Antigravity bridges, canvas grid and timeline tools, video-replication workflows, and the packaged TikTok UGC workflow in `packages/cineloom-skills/`.

## Build and licensing

The inherited architecture and build notes are in [README.md](README.md) and [QUICKSTART.md](QUICKSTART.md). Preserve the scope and notices in [LICENSE](LICENSE), [NOTICE](NOTICE), and [THIRD_PARTY_NOTICES.md). This snapshot does not replace the upstream license or grant trademark rights.

The repository does not contain the local workstation database, model credentials, generated media or installed app binaries. Configure models and local tools separately on each machine.

Upstream GitHub Actions definitions are preserved as inactive reference files in [docs/upstream-workflows](docs/upstream-workflows/). They are not installed as active workflows in this repository.

## Local model services and skills

See [Local integrations](docs/cineloom-local-integrations.md) for the Muse2API service checkout, the built-in Codex/Gemini one-click actions, and how to install the development skills.
