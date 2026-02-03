# GoClaw 🦞

> Personal AI Gateway written in Go - Inspired by OpenClaw

GoClaw là bản viết lại của [OpenClaw](https://github.com/openclaw/openclaw) bằng Go, cung cấp gateway kết nối các nền tảng nhắn tin (Telegram, Discord, WhatsApp) với AI agents (Claude, GPT, Gemini).

## Features

- 🚀 **Fast & Lightweight**: Viết bằng Go, single binary, memory footprint nhỏ
- 📱 **Multi-channel**: Telegram, Discord, WhatsApp (coming soon)
- 🤖 **Multi-model**: Anthropic Claude, OpenAI GPT, Google Gemini
- 🛠️ **Built-in Tools**: exec, read, write, edit, web_search, web_fetch
- 📡 **WebSocket API**: Real-time communication
- ⏰ **Cron Jobs**: Scheduled tasks
- 🔐 **Local-first**: Dữ liệu không qua cloud trung gian

## Installation

```bash
# Clone repo
git clone https://github.com/hangnhat57/goclaw.git
cd goclaw

# Build
go build -o bin/goclaw ./cmd/goclaw

# Or install globally
go install ./cmd/goclaw
```

## Quick Start

```bash
# Initialize config
goclaw config init

# Edit config to add your bot tokens
nano ~/.goclaw/config.json

# Start gateway
goclaw gateway
```

## Configuration

Config file: `~/.goclaw/config.json`

```json
{
  "gateway": {
    "port": 18789,
    "bind": "loopback",
    "auth": {
      "token": "your-secret-token"
    }
  },
  "agents": {
    "default": "main",
    "defaults": {
      "model": "anthropic/claude-sonnet-4-20250514"
    }
  },
  "telegram": {
    "enabled": true,
    "botToken": "YOUR_BOT_TOKEN",
    "allowlist": [123456789]
  }
}
```

## Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                      CHANNELS                                │
├──────────────┬──────────────┬──────────────────────────────┤
│   Telegram   │   Discord    │   WhatsApp (planned)         │
└──────┬───────┴──────┬───────┴──────────────┬───────────────┘
       │              │                       │
       └──────────────┴───────────────────────┘
                           │
                           ▼
              ┌────────────────────────┐
              │        Gateway         │
              │   ws://127.0.0.1:18789 │
              ├────────────────────────┤
              │ • Session Manager      │
              │ • Channel Manager      │
              │ • WebSocket Server     │
              │ • HTTP API             │
              └───────────┬────────────┘
                          │
                          ▼
              ┌────────────────────────┐
              │        Agents          │
              ├────────────────────────┤
              │ • LLM Providers        │
              │ • Tool Execution       │
              │ • Memory               │
              └───────────┬────────────┘
                          │
                          ▼
              ┌────────────────────────┐
              │     LLM Providers      │
              ├──────────┬─────────────┤
              │ Anthropic│   OpenAI    │
              │ (Claude) │    (GPT)    │
              └──────────┴─────────────┘
```

## Project Structure

```
goclaw/
├── cmd/goclaw/          # CLI entry point
│   └── main.go
├── internal/
│   ├── agents/          # Agent logic
│   │   └── runner.go
│   ├── channels/        # Channel adapters
│   │   └── telegram.go
│   ├── config/          # Configuration
│   │   └── types.go
│   ├── gateway/         # Gateway server
│   │   ├── server.go
│   │   ├── session.go
│   │   └── channels.go
│   └── tools/           # Built-in tools
│       ├── tools.go
│       └── web.go
├── pkg/
│   └── llm/             # LLM provider interfaces
│       ├── provider.go
│       ├── anthropic.go
│       └── openai.go
├── go.mod
└── README.md
```

## Commands

```bash
# Start gateway server
goclaw gateway
goclaw gateway --port 8080 --bind lan

# Show status
goclaw status

# Configuration
goclaw config show
goclaw config init

# Health check
goclaw doctor
```

## API Endpoints

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/ws` | WebSocket | Real-time communication |
| `/health` | GET | Health check |
| `/api/v1/status` | GET | Gateway status |
| `/api/v1/sessions` | GET | List sessions |
| `/api/v1/config` | GET | Get config |
| `/v1/chat/completions` | POST | OpenAI-compatible |

## WebSocket Protocol

```json
// Request
{
  "type": "chat",
  "id": "msg-123",
  "payload": {
    "message": "Hello!",
    "sessionKey": "telegram:12345"
  }
}

// Response
{
  "type": "chat.response",
  "id": "msg-123",
  "success": true,
  "data": {
    "text": "Hi! How can I help?"
  }
}
```

## Comparison with OpenClaw

| Feature | OpenClaw (TypeScript) | GoClaw (Go) |
|---------|----------------------|-------------|
| Language | TypeScript/Node.js | Go |
| Binary | Requires Node.js | Single binary |
| Memory | ~100-300MB | ~20-50MB |
| Startup | ~2-5s | ~100ms |
| Channels | 10+ | 2 (WIP) |
| Skills | 50+ | Core only |
| Browser | Playwright | Planned |

## Roadmap

- [x] Gateway server with WebSocket
- [x] Telegram channel
- [x] Anthropic Claude provider
- [x] OpenAI provider
- [x] Basic tools (exec, read, write, edit)
- [x] Web tools (search, fetch)
- [ ] Discord channel
- [ ] WhatsApp channel (Baileys port)
- [ ] Memory/persistence
- [ ] Cron scheduler
- [ ] Browser automation
- [ ] Skills system
- [ ] Control UI

## Development

```bash
# Run with hot reload (using air)
air

# Run tests
go test ./...

# Format code
go fmt ./...

# Lint
golangci-lint run
```

## Contributing

PRs welcome! Please follow Go conventions and add tests.

## License

MIT

## Credits

- [OpenClaw](https://github.com/openclaw/openclaw) - The original inspiration
- [Anthropic](https://anthropic.com) - Claude AI
- [go-telegram-bot-api](https://github.com/go-telegram-bot-api/telegram-bot-api) - Telegram SDK

---

*Built with 🦀 by Nathan Nguyen - 2026*
