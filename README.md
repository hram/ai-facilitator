# AI Facilitator

English · [Русский](README.ru.md)

**A Telegram bot that helps teams agree on what to do next.**

Is the discussion going in circles? Mention the bot right in the chat.

> @bot We're debating the same options again. What could we test to help us decide?

The bot identifies where people disagree and suggests a neutral question or a small experiment. The team makes the decision.

## What it helps with

- **Get a stuck discussion moving.** Ask the bot to unpack a disagreement. In active mode, it can also ask a question when a discussion stalls.
- **Trace a decision.** Use summaries and answers grounded in the original messages to see what the team agreed on, which options it ruled out, and why.
- **Follow through on commitments.** A teammate can confirm a task, opt in to a reminder, and record the result in the same topic.
- **Improve how the team works.** Run a retrospective or draft a team working agreement for the facilitator to confirm.

## Try it locally

With Go 1.26 or later, run `./facilitator telegram demo-mvp` from the repository root. Two simulated conversations show when the bot steps in and when the team moves forward on its own. The demo requires no Telegram bot token or model API key.

## Documentation

The following guides are in Russian.

- [Team user guide](docs/user-guide.md) — chat commands, commitments, and working agreements.
- [Telegram setup and operations](docs/telegram.md) — test groups, operating modes, logs, and data retention.
- [Pilot with Docker Compose](docs/pilot.md) — team preparation, readiness criteria, and sprint reporting.
- [Demos and local testing](docs/local-testing.md) — builds, replay, the JSONL format, and model evaluation.

## License

Distributed under the [MIT License](LICENSE).
