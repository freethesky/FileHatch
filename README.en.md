<p align="center">
  <img src="./ui/public/banner.png" alt="FileHatch Banner" width="600">
</p>

# FileHatch V0.18.0-FS.01

**English** | [한국어](README.md)

**Self-Hosted Cloud File Sharing System**

> **Beta**: This project is currently in beta. Thorough testing is recommended before production use.

> **Fork**: This repository is a fork of [svrforum/FileHatch](https://github.com/svrforum/FileHatch). On top of the upstream release it adds file version history, admin web/SMB session management, admin runtime settings, and optional search, monitoring and log aggregation. Versions are labeled `V<upstream version>-FS.<sequence>` (e.g. V0.18.0-FS.01) and deployment images are published to GHCR (`ghcr.io/freethesky/filehatch-*`).

[![Go Version](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go)](https://golang.org/)
[![React](https://img.shields.io/badge/React-18.3-61DAFB?logo=react)](https://reactjs.org/)
[![TypeScript](https://img.shields.io/badge/TypeScript-5.6-3178C6?logo=typescript)](https://www.typescriptlang.org/)
[![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker)](https://www.docker.com/)
[![Status](https://img.shields.io/badge/Status-Beta-yellow.svg)]()

## Overview

FileHatch is a secure and feature-rich self-hosted cloud storage solution. It can replace commercial solutions like Dropbox, OneDrive, and ShareFile while maintaining complete control over your data.

### Key Features

- **Multi-Protocol Access**: Web UI, SMB/CIFS, WebDAV support
- **Strong Security**: JWT authentication, 2FA (TOTP), SSO/OIDC integration, brute-force protection
- **Document Editing**: OnlyOffice integration for in-browser Office document editing
- **Team Collaboration**: Shared drives, file sharing, real-time notifications
- **PWA Support**: Installable like a mobile/desktop app
- **Workspace and admin center**: File views, trash and the admin center share the V5 layout. System and SSO settings use tabs.
- **File versions (fork)**: Keeps previous content before overwrites from web, WebDAV, OnlyOffice, SMB and S3, with restore in the details panel
- **Session management (fork)**: View and revoke web login sessions and SMB connections
- **Runtime settings (fork)**: Change external URL, CORS, log level, OnlyOffice connection and more in the admin center (DB first, `.env` fallback)
- **Optional operations tooling (fork)**: Elasticsearch file search, Prometheus/Grafana metrics and ELK log aggregation overlays
- **Fully Containerized**: Easy deployment with Docker Compose

---

## Screenshots

> V0.18.0-FS.01 rendered with demo data. No real user or file information is included.

| My files | File details and previous versions |
|---|---|
| ![My files](assets/screenshots/files.png) | ![File details and previous versions](assets/screenshots/file-details.png) |
| **Admin session management (web)** | **SMB sessions and open files** |
| ![Admin session management](assets/screenshots/admin-sessions.png) | ![SMB sessions](assets/screenshots/admin-smb-sessions.png) |
| **Server resource usage** | **System settings (files and storage)** |
| ![Server resource usage](assets/screenshots/admin-system-info.png) | ![System settings](assets/screenshots/admin-settings.png) |

---

## Tech Stack

### Backend (Go API Server)
| Technology | Version | Purpose |
|------------|---------|---------|
| Go | 1.24 | Main language |
| Echo | v4.15 | Web framework |
| PostgreSQL | 17 | Primary database |
| Valkey | 8.1 | Cache/Session (Redis compatible) |
| TUS | v2.4 | Resumable file uploads |
| JWT | v5 | Authentication tokens |
| Gorilla WebSocket | v1.5 | Real-time notifications |
| pquerna/otp | v1.4 | TOTP two-factor authentication |
| zerolog | - | Structured logging |

### Frontend (React SPA)
| Technology | Version | Purpose |
|------------|---------|---------|
| React | 18.3 | UI framework |
| TypeScript | 5.6 | Type safety |
| React Router | 7 | Client-side routing |
| Vite | 5.4 | Build tool |
| Zustand | 5.0 | State management |
| TanStack Query | 5.62 | Server state management |
| TanStack Virtual | 3.11 | Virtual scrolling |
| tus-js-client | 4.2 | Resumable uploads |
| Monaco Editor | 0.52 | Code/text editor |
| react-pdf | 10.2 | PDF viewer |

### Infrastructure
| Technology | Purpose |
|------------|---------|
| Docker & Docker Compose | Container orchestration |
| Express.js 4.21 | UI reverse proxy |
| Samba 4.20 | SMB/CIFS file sharing |
| OnlyOffice (optional) | Office document editing |
| Keycloak 26.5.1 (optional) | SSO/OIDC authentication |

---

## Feature Details

### Authentication and Security
- **JWT-based Authentication**: Secure token-based authentication
- **Two-Factor Authentication (TOTP)**: Compatible with Google Authenticator, Authy, etc.
  - Easy setup via QR code scanning
  - 8 backup codes provided
- **SSO Integration**: OIDC protocol support
  - Keycloak, Google, Azure AD, GitHub, etc.
  - Auto user creation option
  - Domain restriction settings
- **Role-Based Access Control**: Admin/regular user separation
- **ACL-Based Permission Management**: Fine-grained file/folder permissions
- **Brute-Force Protection**: Login attempt limiting and automatic blocking
- **Audit Logging**: Immutable audit trail for all operations

### File Management
- **Upload**
  - TUS protocol-based resumable uploads
  - Drag and drop (files and folders)
  - Folder structure preserving uploads
  - Upload progress and speed display
  - Upload pause/resume/cancel
  - Upload panel (overall progress, individual file management)
- **Transfer Operations (Move/Copy/Compress)**
  - Background task support
  - Transfer panel (progress, speed, time remaining)
  - Task cancellation
- **Download**
  - Individual file download
  - ZIP folder download (with caching)
  - Multi-file ZIP compression download
  - Download progress display
- **File Operations**
  - Rename, copy, move
  - Trash (restore, permanent delete)
  - Multi-select (Ctrl+click, Shift+click)
  - Batch operations (delete, download)
  - File locking (prevent concurrent editing)
  - Favorites/star feature
  - File compression/extraction (ZIP)
- **File Metadata**
  - File description
  - Tag system (with autocomplete)
  - Tag-based search
  - Marquee selection (drag to select area)
- **File Creation**
  - Text files (txt, md, html, json)
  - Office documents (docx, xlsx, pptx)
- **Search**
  - Filename, tag, description search
  - Pagination support
  - Real-time local filtering

### File versions and restore

Open **Previous versions** in the file details panel to list and restore a revision. Local history defaults to 20 revisions per file, 30 days of retention, and 1024 MB per owner. A filesystem watcher captures SMB changes. Supported S3 operations retain revisions under a hidden bucket prefix. See the `FILE_VERSIONS_*` settings in `.env.example`.

### File Preview and Editing
- **Preview Support**
  - Images (JPEG, PNG, GIF, WebP, SVG)
  - Videos (MP4, WebM, MOV) - inline player
  - Audio (MP3, WAV, OGG) - inline player
  - PDF documents - page navigation, zoom
  - Text/code files - syntax highlighting
  - ZIP files (content browsing, individual file download, extraction)
- **Thumbnail System**
  - Automatic thumbnail generation
  - Responsive sizes (64px ~ 512px)
  - Disk + Valkey dual caching
- **Document Editing**
  - Monaco Editor-based text/code editing
    - Syntax highlighting (JavaScript, TypeScript, Python, Go, etc.)
    - Find and replace
    - Line numbers, code folding
    - Auto-save
  - OnlyOffice integration (optional)
    - Word, Excel, PowerPoint editing
    - Real-time auto-save

### File Sharing

#### Download Links
Securely share files/folders with external users
- Unique share URL generation
- Password protection (optional)
- Expiration time setting
- Maximum access count limit
- Login required option
- Access statistics tracking

#### Upload Links
Collect files from external users
- Folder-based upload links
- Password protection
- File size limit
- Allowed extensions setting
- Total upload capacity limit
- Upload count limit

#### User-to-User Sharing
Share files with users within the system
- Read-only / Read+Write permissions
- Share message attachment
- Shared files list (/shared-with-me)
- Share notifications (real-time)

### Shared Drives (Team Folders)
Shared workspace for team collaboration
- Admins create/manage drives
- Add/remove members
- Permission management (read-only, read/write)
- Storage quota settings
- Auto permission assignment on user creation
- Drive search (when 5+ drives)

### Storage Management
- **Per-User Home Folder** (`/home/{username}`)
- **Shared Drives** (`/shared-drives/{drive-name}`)
- **Shared With Me** (`/shared-with-me`)
- **Storage Quotas**: Per-user capacity limits
- **Real-time Usage Display**
- **SMB/CIFS Access**: Windows Explorer, macOS Finder
- **WebDAV Access**: Desktop app integration

### WebDAV Configuration

FileHatch fully supports the WebDAV protocol, allowing file access from various clients.

| Item | Value |
|------|-------|
| URL | `http://server:3080/api/webdav/` |
| Authentication | Username/Password (Basic Auth) |

**Client Configuration**
- **Windows**: Map Network Drive → `http://server:3080/api/webdav/`
- **macOS**: Finder → Go → Connect to Server → `http://server:3080/api/webdav/`
- **Linux**: davfs2, Nautilus, Dolphin - enter WebDAV URL
- **Desktop Apps**: Cyberduck, Mountain Duck, WinSCP, etc.

> ⚠️ **Note**: URL must include trailing `/`.

### User Experience
- **Real-time Notifications**: WebSocket-based file change notifications
- **Dark Mode**: System settings sync
- **Responsive Design**: Mobile/tablet support
- **Virtual Scrolling**: Large folder performance optimization (100+ files)
- **Context Menu**: Right-click quick actions
- **Keyboard Shortcuts**: File navigation and operations (see table below)
- **File Details Panel**: Metadata, statistics display
- **Toast Notifications**: Operation result feedback

#### Keyboard Shortcuts

| Shortcut | Action |
|----------|--------|
| `↑` / `↓` / `←` / `→` | Navigate files |
| `Enter` | Open file/folder |
| `Delete` | Move to trash |
| `F2` | Rename |
| `Ctrl+C` | Copy |
| `Ctrl+X` | Cut |
| `Ctrl+V` | Paste |
| `Ctrl+Z` | Undo |
| `Ctrl+Y` | Redo |
| `Ctrl+F` | Search |
| `Ctrl+A` | Select all |
| `Space` | Toggle selection |
| `Shift+Click` | Range select |
| `Ctrl+Click` | Multi-select |
| `ESC` | Close modal / Clear selection |
| Type characters | Type-ahead search (jump to filename) |

### Admin Features
- **User Management**: CRUD, activate/deactivate
- **Shared Drive Management**: Create, member management
- **System Settings**: Trash retention, default quotas, password policy, external URL/CORS/log level, thumbnail cache, OnlyOffice connection, SMB workgroup
- **SSO Provider Management**: OIDC settings
- **Audit Logs**: Detailed filtering, export
- **SMB Management**: User sync, password management, access-denied auditing (`smb_denied`)
- **Session Management**: List, revoke, revoke per user and clean up web sessions; list SMB sessions and open files and disconnect them
- **System Info**: Server status, CPU/memory/disk/network usage with live trends

---

## System Architecture

```
+---------------------------------------------------------------------+
|                           Clients                                    |
|  +----------+  +----------+  +----------+  +--------------------+   |
|  |  Browser |  |   SMB    |  |  WebDAV  |  |  Mobile/Desktop    |   |
|  +----+-----+  +----+-----+  +----+-----+  +---------+----------+   |
+-------|-----------+-----------+------------------+------------------+
        |           |           |                  |
        v           v           v                  v
+---------------------------------------------------------------------+
|                       Docker Network                                 |
|  +---------------------------------------------------------------+  |
|  |                                                               |  |
|  |  :3080 UI Server (Express)  <---->  :8080 API Server (Go)    |  |
|  |  |- Static files                    |- Auth (JWT/2FA/SSO)    |  |
|  |  |- API Proxy                       |- File Operations       |  |
|  |  +- WebSocket Proxy                 |- Share Management      |  |
|  |                                     |- TUS Upload            |  |
|  |  :445 Samba (SMB/CIFS)              |- WebSocket             |  |
|  |  +- Network file sharing            |- WebDAV                |  |
|  |                                     +- OnlyOffice            |  |
|  |                                                               |  |
|  +---------------------------------------------------------------+  |
|                              |                                       |
|                              v                                       |
|  +---------------------------------------------------------------+  |
|  |                    Shared Volume (/data)                      |  |
|  |  |- /users/      - User home directories                      |  |
|  |  |- /shared/     - Shared drives                              |  |
|  |  +- /.cache/     - Thumbnail/preview cache                    |  |
|  +---------------------------------------------------------------+  |
|                              |                                       |
|                              v                                       |
|  +---------------------+  +-------------------------------------+   |
|  |  PostgreSQL (DB)    |  |  Valkey (Cache/Session)             |   |
|  |  +- 13 tables       |  |  +- Sessions, thumbnails, stats     |   |
|  +---------------------+  +-------------------------------------+   |
|                                                                      |
|  Optional Services:                                                  |
|  +---------------------+  +-------------------------------------+   |
|  |  OnlyOffice (:8088) |  |  Keycloak (:8180)                   |   |
|  |  +- Document editing|  |  +- SSO/OIDC                        |   |
|  +---------------------+  +-------------------------------------+   |
+---------------------------------------------------------------------+
```

---

## Quick Start

### Requirements
- Docker Engine 24.0+
- Docker Compose v2.20+
- Minimum 4GB RAM
- Available ports: 3080 (web), 445/139 (SMB)

### Installation and startup

Clone the repository for a fresh installation, or use your existing checkout.

```sh
git clone https://github.com/freethesky/FileHatch.git
cd FileHatch
```

For a fresh install, copy `.env.example` to `.env`. Keep your existing environment file and encryption keys when upgrading. For deployment, set `DB_USER`, `DB_NAME`, `DB_PASS`, and an `INITIAL_ADMIN_PASSWORD` of at least 12 bytes. Set the JWT and encryption keys individually as described in the example file.

To run published images:

```sh
docker compose -f docker-compose.yml config --quiet
docker compose -f docker-compose.yml up -d
```

The deployment Compose file uses the fork images `ghcr.io/freethesky/filehatch-{api,ui,samba}:0.18.0-FS.01` for the API, UI and Samba. Override the image path and tag in `.env`.

| Variable | Default | Description |
|---|---|---|
| `IMAGE_PREFIX` | `ghcr.io/freethesky/filehatch` | Image path. Use `svrforum/filehatch` for the upstream images |
| `IMAGE_TAG` | `0.18.0-FS.01` | Image tag. Fork release V0.18.0-FS.01 uses tag `0.18.0-FS.01` |

- An existing `.env` that only sets an upstream tag such as `IMAGE_TAG=0.18.0` will not resolve under the fork path. When switching to the fork, change `IMAGE_TAG` to a fork tag; to keep the upstream images, also set `IMAGE_PREFIX=svrforum/filehatch`.
- The upstream images do not include the features or DB migrations added in this fork. Moving data that has run on the fork images back to the upstream images has not been verified.
- If the fork images are not published yet or are private, build the current checkout locally as shown below.

To build the current checkout locally:

```sh
docker compose -f docker-compose-dev.yaml config --quiet
docker compose -f docker-compose-dev.yaml up -d --build
```

### Using a Reverse Proxy (NPM, Nginx, etc.)

If accessing via an external domain, add the following to your `.env` file:

```bash
# External URL (required - prevents Mixed Content errors)
EXTERNAL_URL=https://your-domain.com

# CORS allowed origins
CORS_ALLOWED_ORIGINS=https://your-domain.com

# WebSocket allowed origins
ALLOWED_ORIGINS=https://your-domain.com
```

### Runtime settings in the admin center

Open **Admin Center → System Settings** at `/fhadmin/settings`. Saved database values take precedence over environment defaults. Settings include audit retention, thumbnail cache size, document server addresses, public URL, CORS and WebSocket origins, log level and SMB workgroup.

### Access Information

| Protocol | URL | Description |
|----------|-----|-------------|
| Web UI | http://localhost:3080 | Main web interface |
| SMB (Windows) | `\\localhost\home` | Access via Windows Explorer |
| SMB (Mac/Linux) | `smb://localhost/home` | Access via Finder/File Manager |
| WebDAV | http://localhost:3080/api/webdav/ | WebDAV client integration |

### Default Account

```
Username: admin
Password: value of INITIAL_ADMIN_PASSWORD in .env (deployment configuration)
```

> **First Login**: On first login with the default admin account, you will be prompted to change your username and password through the initial setup screen. This is a mandatory step for security.

> **Security Warning**: The initial setup screen only appears once. Make sure to remember your new credentials!

---

## Runtime Options

### Docker Compose Profiles

FileHatch uses Docker Compose profiles to enable optional features.

| Command | Included Services | Purpose |
|---------|-------------------|---------|
| `docker compose up -d` | API, UI, DB, Valkey, Samba | Basic installation |
| `docker compose --profile office up -d` | Basic + OnlyOffice | Document editing |
| `docker compose --profile sso up -d` | Basic + Keycloak | SSO authentication |
| `docker compose --profile office --profile sso up -d` | All services | Full features |

### Optional service overlays

| Feature | Additional Compose file | Default access |
|---|---|---|
| Elasticsearch file search | `docker-compose-search.yaml` | File search UI, with filesystem fallback when the index is unavailable |
| Prometheus and Grafana | `docker-compose-monitoring.yaml` | Grafana at `http://127.0.0.1:3300` |
| Logstash, Elasticsearch and Kibana | `docker-compose-logging.yaml` | Kibana at `http://127.0.0.1:5601` |

Set the credentials required by each selected overlay first. See the [operations guide](ops/observability/README.md) for variable names and retention settings. For example, to run the local source with indexed search:

```sh
docker compose -f docker-compose-dev.yaml -f docker-compose-search.yaml up -d --build
```

### Service Ports

| Service | Port | Protocol | Description |
|---------|------|----------|-------------|
| UI | 3080 | HTTP | Web interface |
| SMB | 445, 139 | SMB/CIFS | Windows file sharing |
| WebDAV | 3080/webdav | HTTP | WebDAV client |
| OnlyOffice | 8088 | HTTP | Document editing server (--profile office) |
| Keycloak | 8180 | HTTP | SSO authentication server (--profile sso) |
| PostgreSQL | 5432 | TCP | Database (internal) |
| Valkey | 6379 | TCP | Cache server (internal) |

---

## Advanced Configuration

### OnlyOffice Document Editor (Optional)

Edit Office documents (Word, Excel, PowerPoint) directly in the browser.

```bash
# Start with OnlyOffice
docker compose --profile office up -d

# Check OnlyOffice status
docker compose logs onlyoffice
```

OnlyOffice settings:
- Internal URL: `http://onlyoffice` (Docker network)
- External URL: `http://serverIP:8088`
- For external access, set `ONLYOFFICE_PUBLIC_URL` in `.env`

For an external OnlyOffice server, set these three addresses in **Admin Center → System Settings**:

| Address | Used by | Environment fallback |
|---|---|---|
| Public document server URL | Browser loads the editor | `ONLYOFFICE_PUBLIC_URL` |
| Document server URL reachable by FileHatch | API checks health and retrieves edited files | `ONLYOFFICE_INTERNAL_URL` |
| FileHatch base URL reachable by OnlyOffice | Document downloads and save callbacks, including editable shares | `API_INTERNAL_URL` |

Use a trusted document server configured for this integration's unsigned document configuration (Document Server JWT disabled). Use HTTPS for the browser-facing editor on an HTTPS FileHatch site. Enter the FileHatch base URL without a trailing `/api`. The local `office` profile is optional with an external server. Clear a field to restore its environment fallback. After saving, open a test document, edit it, save, and reopen it to verify the round trip.

### SSO (Keycloak) Integration (Optional)

Set up OIDC-based Single Sign-On.

```bash
# 1. Start with SSO profile
docker compose --profile sso up -d

# 2. Wait until Keycloak is ready (about 2 minutes)
docker compose logs -f keycloak
# Ready when "Running the server" message appears

# 3. Initial Keycloak setup (first time only)
./scripts/setup-keycloak.sh
```

Keycloak admin console: http://localhost:8180/auth
- Username: `admin`
- Password: `KEYCLOAK_ADMIN_PASSWORD` (changeable in `.env`)

> **Warning**: Make sure to change `KEYCLOAK_ADMIN_PASSWORD` in production.

### Run Office and SSO together

```bash
# Use both OnlyOffice + Keycloak
docker compose --profile office --profile sso up -d

# Check status
docker compose ps
```

### Useful Commands

```bash
# Check service status
docker compose ps

# Check logs (real-time)
docker compose logs -f

# Specific service logs
docker compose logs -f api

# Restart service
docker compose restart api

# Stop all
docker compose down

# Delete all including volumes (data will be deleted!)
docker compose down -v

# Rebuild images
docker compose -f docker-compose-dev.yaml build --no-cache

# Run API tests
./scripts/test-api.sh

# Check migration status
./scripts/migrate.sh status

# Backup
./scripts/backup.sh
```

### Environment Variables

#### API Server
| Variable | Default | Description |
|----------|---------|-------------|
| `DB_HOST` | db | PostgreSQL host |
| `DB_PORT` | 5432 | PostgreSQL port |
| `DB_USER` | fh_user | Database user |
| `DB_PASS` | Required for deployment | Database password |
| `DB_NAME` | fh_main | Database name |
| `VALKEY_HOST` | valkey | Valkey host |
| `VALKEY_PORT` | 6379 | Valkey port |
| `JWT_SECRET` | (auto-generated) | JWT signing key (**must change in production**) |
| `ENCRYPTION_KEY` | (auto-generated) | Sensitive data encryption key |
| `EXTERNAL_URL` | - | External access URL (required for reverse proxy) |
| `CORS_ALLOWED_ORIGINS` | * | Allowed CORS origins |
| `ALLOWED_ORIGINS` | - | WebSocket allowed origins (required for reverse proxy) |
| `LOGIN_ATTEMPT_LIMIT` | 5 | Login attempt limit |
| `LOGIN_LOCKOUT_DURATION` | 15m | Login lockout duration |
| `TRASH_RETENTION_DAYS` | 30 | Trash retention period (days) |
| `FILE_LOCK_TIMEOUT` | 30m | File lock auto-release timeout |
| `FILE_VERSIONS_ENABLED` | true | Keep previous file versions |
| `FILE_VERSIONS_MAX_PER_FILE` | 20 | Versions kept per file |
| `FILE_VERSIONS_RETENTION_DAYS` | 30 | Version retention (days) |
| `FILE_VERSIONS_OWNER_QUOTA_MB` | 1024 | Version storage limit per owner (MB) |
| `FILE_VERSIONS_CAPTURE_EXTERNAL` | true | Capture versions for writes outside the API (SMB) |
| `FILEHATCH_SEARCH_URL` | - | Elasticsearch URL for search (empty = built-in disk search) |

#### UI Server
| Variable | Default | Description |
|----------|---------|-------------|
| `API_URL` | http://api:8080 | API server internal URL |
| `ONLYOFFICE_URL` | http://onlyoffice | OnlyOffice internal URL |
| `ONLYOFFICE_PUBLIC_URL` | - | OnlyOffice external access URL |

---

## Directory Structure

```
FileHatch/
├── api/                          # Go backend
│   ├── handlers/                 # HTTP handlers (~61 files)
│   │   ├── auth.go               # Authentication (JWT, Login)
│   │   ├── auth_user.go          # User CRUD
│   │   ├── handler.go            # File/folder CRUD
│   │   ├── operations.go         # Rename/Move/Copy
│   │   ├── search.go             # File search
│   │   ├── share.go              # Download sharing
│   │   ├── upload_share.go       # Upload sharing
│   │   ├── file_share_handler.go # User-to-user sharing
│   │   ├── shared_folder_handler.go # Shared drives
│   │   ├── onlyoffice.go         # OnlyOffice integration
│   │   ├── sso.go                # SSO core
│   │   ├── sso_callback.go       # OAuth callback
│   │   ├── trash.go              # Trash
│   │   ├── audit.go              # Audit logs
│   │   ├── websocket.go          # Real-time notifications
│   │   ├── webdav.go             # WebDAV
│   │   ├── thumbnail.go          # Thumbnail generation
│   │   └── ...
│   ├── database/                 # DB connection
│   ├── main.go                   # Entry point (~500 lines)
│   └── Dockerfile
├── ui/                           # React frontend
│   ├── src/
│   │   ├── api/                  # API clients (11)
│   │   │   ├── client.ts         # Common API client
│   │   │   ├── auth.ts           # Auth API
│   │   │   ├── files.ts          # Files API
│   │   │   └── ...
│   │   ├── components/           # React components (65+)
│   │   │   ├── FileList.tsx      # Main file browser
│   │   │   ├── filelist/         # FileList sub-components
│   │   │   ├── Admin*.tsx        # Admin pages
│   │   │   └── ...
│   │   ├── hooks/                # Custom hooks (15)
│   │   │   ├── useToast.ts
│   │   │   ├── useLocalSearch.ts
│   │   │   ├── useFileMetadata.ts
│   │   │   └── ...
│   │   ├── stores/               # Zustand stores
│   │   └── styles/               # Global styles
│   ├── server.cjs                # Express server
│   └── Dockerfile
├── samba/                        # Samba configuration
│   ├── smb.conf.template
│   ├── entrypoint.sh
│   └── Dockerfile
├── db/                           # Database
│   └── init.sql                  # Schema (13 tables)
├── scripts/                      # Utility scripts
│   └── setup-keycloak.sh
├── data/                         # File storage (volume)
├── docker-compose.yml            # Default configuration
└── docker-compose-sso.yaml       # SSO configuration
```

---

## API Reference

### Authentication

| Method | Endpoint | Description |
|--------|----------|-------------|
| POST | `/api/auth/login` | Login |
| POST | `/api/auth/logout` | Logout |
| POST | `/api/auth/initial-setup` | Initial admin setup |
| GET | `/api/auth/initial-setup/status` | Check initial setup status |
| POST | `/api/auth/2fa/verify` | 2FA code verification |
| GET | `/api/auth/profile` | Get profile |
| PUT | `/api/auth/profile` | Update profile |
| PUT | `/api/auth/password` | Change password |
| GET | `/api/auth/2fa/status` | Check 2FA status |
| POST | `/api/auth/2fa/setup` | Start 2FA setup |
| POST | `/api/auth/2fa/enable` | Enable 2FA |
| DELETE | `/api/auth/2fa/disable` | Disable 2FA |
| GET | `/api/auth/sso/providers` | SSO provider list |
| GET | `/api/auth/sso/auth/:id` | SSO auth URL |
| GET | `/api/auth/sso/callback/:id` | OAuth callback |

### File Management

| Method | Endpoint | Description |
|--------|----------|-------------|
| GET | `/api/files` | File list (pagination) |
| GET | `/api/files/search` | File search |
| GET | `/api/files/recent` | Recent files |
| GET | `/api/files/*` | File download |
| DELETE | `/api/files/*` | Delete file |
| POST | `/api/files/rename` | Rename |
| POST | `/api/files/move` | Move |
| POST | `/api/files/copy` | Copy |
| POST | `/api/files/create` | Create new file |
| PUT | `/api/files/content/*` | Save file content |
| POST | `/api/folders` | Create folder |
| GET | `/api/folders/stats/*` | Folder stats |
| GET | `/api/zip/*` | ZIP download |
| POST | `/api/files/compress` | Compress files/folders |
| POST | `/api/files/extract` | Extract ZIP archive |
| GET | `/api/zip/preview/*` | Preview ZIP file contents |
| GET | `/api/file-versions?path=…` | List file revisions |
| POST | `/api/file-versions/restore` | Restore a selected revision |

### Upload (TUS Protocol)

| Method | Endpoint | Description |
|--------|----------|-------------|
| POST | `/api/upload/` | Start upload |
| PATCH | `/api/upload/*` | Chunk upload |
| HEAD | `/api/upload/*` | Upload status |
| DELETE | `/api/upload/*` | Cancel upload |

### File Locking

| Method | Endpoint | Description |
|--------|----------|-------------|
| POST | `/api/files/lock/*` | Lock file |
| DELETE | `/api/files/lock/*` | Unlock file |
| GET | `/api/files/lock/*` | Check lock status |

### Starred/Favorites

| Method | Endpoint | Description |
|--------|----------|-------------|
| GET | `/api/starred` | List starred files |
| POST | `/api/starred/*` | Add to starred |
| DELETE | `/api/starred/*` | Remove from starred |

### Share Links

| Method | Endpoint | Description |
|--------|----------|-------------|
| POST | `/api/shares` | Create share |
| GET | `/api/shares` | My shares list |
| DELETE | `/api/shares/:id` | Delete share |
| GET | `/api/s/:token` | Share info (public) |
| GET | `/api/s/:token/download` | Share download |
| GET | `/api/u/:token` | Upload share info |
| POST | `/api/u/:token/upload/` | Upload file via upload share |

### User-to-User Sharing

| Method | Endpoint | Description |
|--------|----------|-------------|
| POST | `/api/file-shares` | Share file |
| GET | `/api/file-shares/shared-by-me` | Files I shared |
| GET | `/api/file-shares/shared-with-me` | Files shared with me |
| DELETE | `/api/file-shares/:id` | Cancel share |

### Shared Drives

| Method | Endpoint | Description |
|--------|----------|-------------|
| GET | `/api/shared-folders` | My shared drives list |
| GET | `/api/admin/shared-folders` | All shared drives (admin) |
| POST | `/api/admin/shared-folders` | Create (admin) |
| PUT | `/api/admin/shared-folders/:id` | Update (admin) |
| DELETE | `/api/admin/shared-folders/:id` | Delete (admin) |
| POST | `/api/admin/shared-folders/:id/members` | Add member |
| DELETE | `/api/admin/shared-folders/:id/members/:userId` | Remove member |

### Admin

| Method | Endpoint | Description |
|--------|----------|-------------|
| GET | `/api/admin/users` | User list |
| POST | `/api/admin/users` | Create user |
| PUT | `/api/admin/users/:id` | Update user |
| DELETE | `/api/admin/users/:id` | Delete user |
| GET | `/api/admin/settings` | Get system settings |
| PUT | `/api/admin/settings` | Update system settings |
| GET | `/api/admin/system-info` | System info |
| GET | `/api/admin/sessions` | Web sessions and summary |
| POST | `/api/admin/sessions/:id/revoke` | Revoke a session |
| POST | `/api/admin/sessions/revoke-user` | Revoke all sessions of a user |
| POST | `/api/admin/sessions/revoke-others` | Revoke all sessions except mine |
| DELETE | `/api/admin/sessions/cleanup` | Clean up expired sessions |
| GET | `/api/admin/smb/sessions` | SMB sessions and open files |
| POST | `/api/admin/smb/sessions/disconnect` | Disconnect an SMB session |
| GET | `/api/audit/logs` | Audit logs |

### Notifications

| Method | Endpoint | Description |
|--------|----------|-------------|
| GET | `/api/notifications` | Notification list |
| PUT | `/api/notifications/:id/read` | Mark as read |
| PUT | `/api/notifications/read-all` | Mark all as read |
| DELETE | `/api/notifications/:id` | Delete notification |

### Other

| Method | Endpoint | Description |
|--------|----------|-------------|
| WS | `/api/ws` | Real-time notification WebSocket |
| ANY | `/api/webdav/*` | WebDAV access |
| GET | `/api/storage/usage` | Storage usage |
| GET | `/api/thumbnail/*` | Get thumbnail |
| GET | `/api/file-metadata/*` | Get file metadata |
| PUT | `/api/file-metadata/*` | Update metadata (description, tags) |
| DELETE | `/api/file-metadata/*` | Delete metadata |
| GET | `/api/file-metadata/tags` | User tag list (for autocomplete) |
| GET | `/api/trash` | Trash list |
| POST | `/api/trash/restore/:id` | Restore from trash |
| DELETE | `/api/trash/:id` | Permanent delete |

---

## Database Schema

| Table | Description | Key Columns |
|-------|-------------|-------------|
| `users` | User accounts | id, username, email, password_hash, totp_secret |
| `acl` | Access control list | path, entity_type, entity_id, permission_level |
| `audit_logs` | Audit logs (immutable) | ts, actor_id, event_type, target_resource, details |
| `shares` | Share links | token, path, share_type, expires_at, password_hash |
| `shared_folders` | Shared drives | name, description, storage_quota, created_by |
| `shared_folder_members` | Drive membership | shared_folder_id, user_id, permission_level |
| `file_shares` | User-to-user sharing | item_path, owner_id, shared_with_id, permission_level |
| `file_metadata` | File metadata | user_id, file_path, description, tags |
| `notifications` | Notifications | user_id, type, title, message, is_read |
| `system_settings` | System settings | key, value, description |
| `sso_providers` | SSO providers | name, provider_type, client_id, issuer_url |
| `starred_files` | Starred/Favorites | user_id, file_path, created_at |
| `file_locks` | File locks | file_path, user_id, locked_at, expires_at |
| `user_sessions` | Web login sessions | token_id, user_id, ip_address, last_activity_at, expires_at, revoked_at |

---

## Security Features

### Implemented Security Features
- JWT token-based authentication
- TOTP-based 2FA (with backup codes)
- Password hashing (bcrypt)
- Sensitive data encryption (AES-256-GCM)
- SQL injection prevention (parameterized queries)
- CORS protection
- Security headers middleware (HSTS, CSP, X-Frame-Options, X-Content-Type-Options, etc.)
- XSS prevention
- IP-based rate limiting
- Brute-force protection (login attempt limiting)
- Audit logging (immutable)
- ACL-based access control

### Required Changes Before Deployment

Make sure to change the following before production deployment:

#### 1. Environment Variables (.env)

| Variable | Default | Description | Generation Method |
|----------|---------|-------------|-------------------|
| `JWT_SECRET` | Dev default | JWT signing key (64+ chars recommended) | `openssl rand -hex 32` |
| `ENCRYPTION_KEY` | Dev default | AES-256 encryption key | `openssl rand -hex 32` |
| `DB_PASS` | Required for deployment | PostgreSQL password | `openssl rand -base64 24` |
| `KEYCLOAK_ADMIN_PASSWORD` | Set by operator | Keycloak admin password | Set strong password |

> **Tip**: Running `./scripts/setup.sh` automatically generates secure values for JWT_SECRET, ENCRYPTION_KEY, and DB_PASS.

#### 2. Default Admin Account

| Item | Default | Action |
|------|---------|--------|
| Username | `admin` | Recommended to create new admin account after first login |
| Password | `INITIAL_ADMIN_PASSWORD` | **Must change immediately after first login** |
| Email | `admin@localhost` | Change to actual email |

#### 3. Security Checklist

```bash
# Pre-deployment checklist
[ ] All secret values in .env file changed
[ ] Admin password changed (after first login)
[ ] CORS_ALLOWED_ORIGINS set to actual domain only
[ ] HTTPS configured (reverse proxy)
[ ] Firewall configured (only necessary ports open)
[ ] Backup scripts configured
```

### Recommended Production Settings

```bash
# .env file example (production)
JWT_SECRET=your_openssl_rand_hex_32_result_here
ENCRYPTION_KEY=your_openssl_rand_hex_32_result_here
DB_PASS=strong_database_password
CORS_ALLOWED_ORIGINS=https://your-domain.com
```

```yaml
# docker-compose.override.yml (optional)
services:
  api:
    environment:
      - LOG_LEVEL=warn
    deploy:
      resources:
        limits:
          cpus: '2'
          memory: 2G
```

---

## Troubleshooting

### Common Issues

**Q: Docker containers won't start.**
```bash
# Check logs
docker compose logs api db valkey

# Restart containers
docker compose down && docker compose up -d
```

**Q: Database connection error**
```bash
# Check DB container status
docker compose exec db pg_isready -U fh_user -d fh_main
```

**Q: Can't access SMB.**
```bash
# Check Samba logs
docker compose logs samba

# Check ports (445 must be open)
netstat -an | grep 445
```

**Q: OnlyOffice documents won't open.**
- Verify started with OnlyOffice profile: `docker compose --profile office up -d`
- Check OnlyOffice container status: `docker compose logs onlyoffice`

**Q: WebDAV connection fails.**
- URL must include trailing `/`: `http://server:3080/api/webdav/`
- Verify authentication method is Basic Auth
- Verify username/password are correct
- For Windows, check if WebClient service is running

**Q: Login is blocked (brute-force protection).**
- Automatically unlocks after 15 minutes
- Admin can manually unlock the account
- `LOGIN_LOCKOUT_DURATION` environment variable adjusts lockout time

**Q: File is locked and cannot be edited.**
- Wait for the lock owner to complete editing
- Automatically unlocks after 30 minutes (`FILE_LOCK_TIMEOUT`)
- Admin can force unlock the file

---

## Development Guide

### Install the git hooks (once per clone)

```bash
./scripts/setup-hooks.sh
```

Hooks have to live in `.git/hooks/`, which is not part of the repository — a
fresh clone has none of them, and every check below is inert until the script
above runs.

| Hook | Checks |
|------|--------|
| `pre-commit` | Tests for the layer you touched, files that must never be committed (`.env`, auth state, build output, keys), secrets and personal data, commit email |
| `pre-push` | Author and committer address of every commit being pushed |

Commit with a **GitHub noreply address**. A personal address cannot be taken
back once it is in a public repository's history.

```bash
git config user.email '<ID>+<username>@users.noreply.github.com'
```

You can find yours under GitHub → Settings → Emails. The same check runs in CI
(`.github/workflows/commit-identity.yml`), so skipping the hooks only defers it
to the pull request.

### Local Development Environment

```bash
# Backend (Go)
cd api
go mod download
go run main.go

# Frontend (React)
cd ui
npm install
npm run dev
```

### Running Tests

```bash
# Go tests
cd api
go test ./handlers/...

# React tests
cd ui
npm run test:run
```

### Build

```bash
# Full build
docker compose -f docker-compose-dev.yaml build

# Individual service build
docker compose -f docker-compose-dev.yaml build api
docker compose -f docker-compose-dev.yaml build ui
```

---

## Roadmap

The current source includes file version history, Elasticsearch search, Prometheus/Grafana monitoring, and ELK log aggregation. Swagger UI is served at `/swagger/index.html`, and Playwright scenarios are under `tests/e2e/`.

Planned work includes expanding API documentation and E2E coverage, improving mobile web usability, offline sync, native mobile apps, encryption at rest, watermarks, and a desktop sync client.

## Contributing

Issues and pull requests are welcome!

1. Fork the repository
2. Create your feature branch (`git checkout -b feature/amazing-feature`)
3. Commit your changes (`git commit -m 'Add some amazing feature'`)
4. Push to the branch (`git push origin feature/amazing-feature`)
5. Open a Pull Request

---

## ☕ Sponsor

If you find FileHatch useful, consider supporting the project!

<a href="https://buymeacoffee.com/svrforum" target="_blank"><img src="https://cdn.buymeacoffee.com/buttons/v2/default-yellow.png" alt="Buy Me A Coffee" height="50"></a>

---

## License

This project does not have a license specified yet. To be updated.

---

## Acknowledgments

This project uses the following open-source projects:

- [Echo](https://echo.labstack.com/) - Go web framework
- [React](https://reactjs.org/) - UI library
- [TUS](https://tus.io/) - Resumable upload protocol
- [OnlyOffice](https://www.onlyoffice.com/) - Document editor
- [Keycloak](https://www.keycloak.org/) - SSO solution
- [Buy Me a Coffee](https://buymeacoffee.com/svrforum) - Support the project
