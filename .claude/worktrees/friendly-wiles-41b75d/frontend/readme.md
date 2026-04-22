# Frontend

## Overview

This frontend is now implemented as a React + Vite + Tailwind checkout UI.
It talks only to the API Gateway and never calls internal services directly.

Current UI features:
- Customer information form
- Payment method selector (Card / COD)
- Cart and order summary
- `POST /api/orders` checkout call with `Idempotency-Key` and `X-Correlation-ID`
- Success and error state display from Ordering responses

## Tech Stack

| Component | Choice |
|------|------|
| Framework | React |
| Package Manager | Bun |
| Build Tool | Vite |
| Styling | Tailwind CSS |

## Styling Decision

Tailwind CSS is the recommended styling approach for this project.

Why this is the best fit here:
- Fast implementation for assignment timelines
- Consistent design tokens and spacing scale
- Easy responsive layouts for desktop and mobile
- Works cleanly with React component-based UI

Recommended conventions:
- Use utility classes first
- Keep reusable UI blocks in small components
- Use a shared theme in global CSS for colors, spacing, and typography tokens

## Getting Started

### Local Development (Bun + Vite)

If the app has not been scaffolded yet, create it with React + Vite:

```bash
# From frontend/
bun create vite . --template react
bun install
```

Run the development server:

```bash
# From frontend/
bun run dev --host 0.0.0.0 --port 3000
```

### Docker Development

```bash
# From project root
docker compose up frontend --build
```

The frontend container should listen on port 3000.

## Project Structure

```
frontend/
├── Dockerfile
├── index.html
├── nginx.conf
├── package.json
├── tailwind.config.js
├── postcss.config.js
├── vite.config.js
├── readme.md
└── src/
```

Main source files:

```text
src/
├── App.jsx
├── main.jsx
├── index.css
```

## Environment Variables

| Variable | Description | Default |
|------|------|------|
| API_BASE_URL | Base URL of API Gateway | http://gateway:8000 |
| FRONTEND_PORT | Host port mapped to frontend container | 3000 |

Vite convention for browser-exposed vars:
- Prefix with VITE_ (example: VITE_API_BASE_URL)

## Build for Production

```bash
# From frontend/
bun run build

# Optional preview
bun run preview --host 0.0.0.0 --port 3000
```

## Notes

- Route all frontend API calls through the API Gateway.
- Do not call internal service containers directly from browser code.
- Keep secrets out of frontend source code.