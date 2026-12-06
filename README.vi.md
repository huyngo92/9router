<div align="center">

<img src="./assets/readme/hero-banner.jpg" alt="ONEhub Proxy — Cổng AI Đa Nguồn, Tự Xoay Vòng Provider & Tối Ưu Token" width="100%" />

<br />

<h1>ONEhub Proxy</h1>

<p>
  <strong>Cổng AI Gateway Nội Bộ, Ghép Đa Provider Tự Chuyển Mạch &amp; Nén Token RTK</strong><br />
  Kết nối <strong>Claude Code</strong>, <strong>OpenAI Codex</strong>, <strong>Cursor</strong>, <strong>Cline</strong>, <strong>Aider</strong> và <strong>Gemini CLI</strong> tới mọi tài khoản OAuth, kho Cloud API miễn phí và Local LLM chỉ bằng <strong>1 file thực thi Go duy nhất</strong>.
</p>

<p>
  <a href="https://github.com/huyngo92/9router/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/huyngo92/9router/ci.yml?branch=master&style=flat-square&logo=githubactions&logoColor=white&label=CI%20Build" alt="CI Build" /></a>
  <img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.26+" />
  <img src="https://img.shields.io/badge/RAM-~18%20MB-10B981?style=flat-square&logo=speedtest&logoColor=white" alt="Single Binary ~18MB RAM" />
  <img src="https://img.shields.io/badge/Giao%20thức-OpenAI%20%7C%20Anthropic%20%7C%20Responses%20%7C%20Gemini-6366F1?style=flat-square" alt="4 Native Protocols" />
  <img src="https://img.shields.io/badge/Tiết%20kiệm%20Token-RTK%20--20~60%25-F97316?style=flat-square" alt="RTK Token Compression" />
  <a href="https://render.com/deploy?repo=https://github.com/huyngo92/9router"><img src="https://img.shields.io/badge/Deploy%20lên-Render-46E3B7?style=flat-square&logo=render&logoColor=black" alt="Deploy to Render" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-F59E0B?style=flat-square" alt="MIT License" /></a>
</p>

<p>
  <a href="./README.md">🇺🇸 English</a> ·
  <strong>🇻🇳 Tiếng Việt</strong> ·
  <a href="./HUONG_DAN.md">📖 Sổ tay Quản trị chi tiết</a> ·
  <a href="#-khởi-chạy-nhanh-trong-60-giây">⚡ Cài đặt nhanh</a> ·
  <a href="#-kiến-trúc-hệ-thống">🧠 Kiến trúc</a> ·
  <a href="#-ghép-đa-provider--auto-combo">🔀 Auto-Combo</a> ·
  <a href="#-kết-nối-công-cụ-lập-trình-ai">🔌 Kết nối IDE/CLI</a>
</p>

</div>

---

## 💡 Vì sao nên dùng ONEhub Proxy?

Khi lập trình với **Claude Code**, **Codex CLI**, **Cursor**, **Cline** hay **OpenCode**, lập trình viên thường xuyên gặp 3 điểm nghẽn lớn:
1. Đang refactor dở thì đụng trần hạn mức `429 Rate Limit` hoặc hết quota gói thuê bao.
2. Nhà cung cấp đổi tên / ngưng hỗ trợ model khiến danh sách `/v1/models` báo lỗi liên tục.
3. Output từ các lệnh `git diff`, `go test`, `grep` quá dài làm tốn 40–60% lượng token ngữ cảnh.

**ONEhub Proxy** chạy ngay trên máy cá nhân tại `http://127.0.0.1:8317` dưới dạng **1 binary Go duy nhất (~18 MB RAM)** và giải quyết trọn vẹn:

- **Ghép đa Provider & Chuyển mạch tức thì (Zero-Downtime Rollover)**: Gom chung **gói thuê bao OAuth** (Claude Pro/Max, ChatGPT Codex, Gemini/Antigravity, Kiro AWS, Qwen, Grok) + **8 kho API miễn phí** (NVIDIA NIM, Groq, Cerebras, OpenRouter `:free`, Mistral Codestral, Google AI Studio, GitHub Models, SambaNova) + **Local LLM** (Ollama, LM Studio, llama.cpp, vLLM).
- **Health Guard — Tự kiểm tra & Loại bỏ Model chết**: Chủ động quét ngầm sức khoẻ từng model, tự cách ly khi gặp lỗi liên tiếp và **ẩn ngay khỏi `/v1/models`, `/v1beta/models`** để IDE không bao giờ gọi nhầm.
- **Auto-Combo Xoay vòng Đan xen**: Tự sinh các nhóm `auto-roll`, `auto-smart`, `auto-strong`, `auto-balanced`, `auto-fast` đan xen `Provider A → Provider B → Provider C` nhằm cộng dồn hạn mức RPM/TPM.
- **Nén Token RTK + Headroom (`-20%` đến `-60%`)**: Lọc mã màu ANSI, thanh tiến trình, rút gọn log `git` / `test` trùng lặp, tự chèn `cache_control` cho Anthropic và trả kết quả tức thì từ **SQLite WAL Exact Cache**.
- **Định tuyến phân tầng Claude Code (Tier Routing)**: Tách riêng tầng `Opus` (kiến trúc sâu), `Sonnet` (viết code), `Haiku` & `Subagent` (tác vụ phụ tốc độ cao) sang các nguồn tối ưu hoặc miễn phí 100%.

### Bảng so sánh nhanh

| Tính năng | **ONEhub Proxy** | Các bộ Router Node.js / Python | Proxy đơn nhà cung cấp |
| :--- | :---: | :---: | :---: |
| **Tài nguyên vận hành** | **1 file Go (~18 MB RAM)** | Node/Python + Redis/Postgres (250–800 MB) | Go/Node (~30–120 MB) |
| **Cơ sở dữ liệu** | **SQLite WAL tích hợp sẵn (`onehub-data.db`)** | Cần cài Postgres / lưu file JSON rời | Không lưu lịch sử |
| **Giao thức chuẩn** | **OpenAI Chat · Responses · Anthropic · Gemini** | Thường chỉ có OpenAI Chat | Chỉ 1 giao thức |
| **Tự lọc Model lỗi** | **Quét chủ động + Cách ly thụ động + Ẩn khỏi `/v1/models`** | Phải xoá thủ công trong config | Không có |
| **Ghép đa Provider** | **`auto-roll` + Cú pháp gộp `modelA\|modelB@provider`** | Cấu hình thủ công phức tạp | Chỉ 1 nguồn |
| **Chuyển mạch khi lỗi 429/5xx** | **Nhảy sang Provider khác trước byte SSE đầu tiên** | Thường làm đứt luồng đang chat | Chỉ thử lại cùng 1 hãng |
| **Tiết kiệm Token Tool Output** | **Tích hợp sẵn RTK + Headroom (`-20~60%` token)** | Phải cài công cụ ngoài | Không có |
| **Tách tầng Claude Code** | **Hỗ trợ sẵn `Opus` / `Sonnet` / `Haiku` / `Subagent`** | Hạn chế hoặc cấu hình tay | Không có |
| **OAuth + Plugin động** | **Claude, Codex, Gemini, Grok + Kiro AWS 1-Click** | Chỉ API key hoặc OAuth đơn lẻ | 1–2 nguồn OAuth |

---

## 🧠 Kiến trúc Hệ thống

<div align="center">
  <img src="./assets/readme/architecture.svg" alt="Kiến trúc tổng thể ONEhub Proxy" width="100%" />
</div>

### Cơ chế Tự động Chuyển mạch Đa Provider & Health Guard

Khi nguồn chính báo `429 Hết hạn mức`, `503 Quá tải` hoặc hết hạn token **trước khi byte dữ liệu đầu tiên gửi về IDE**, ONEhub Proxy lập tức chuyển tiếp sang nhà cung cấp tiếp theo trong Combo và tự dịch đổi giao thức mà không làm gián đoạn phiên làm việc:

<div align="center">
  <img src="./assets/readme/failover-flow.svg" alt="Luồng chuyển mạch tự động Pre-Commit Failover" width="100%" />
</div>

---

## 🖥️ Giao diện Quản trị Web Tích hợp (`/ui/`)

Giao diện quản trị viết bằng React được nhúng thẳng vào trong binary tại `http://127.0.0.1:8317/ui/` (hỗ trợ cả giao diện **Sáng** và **Tối**):

<div align="center">
  <img src="./assets/readme/ui-dashboard.png" alt="Bảng điều khiển Tổng quan & Luồng kết nối Realtime" width="100%" />
  <p><em>Tổng quan &amp; Biểu đồ hạt chuyển động (Particle Flow) — Theo dõi trực tiếp luồng gọi từ Khoá Client → Model → Nhà cung cấp lưu trên SQLite WAL.</em></p>
</div>

<table>
  <tr>
    <td width="50%" valign="top">
      <img src="./assets/readme/ui-optimizer.png" alt="Health Guard, Auto-Combo & Tối ưu RTK" width="100%" />
      <p align="center"><strong>Health Guard, Auto-Combo &amp; Nén RTK</strong><br/><sub>Tự quét loại bỏ model chết khỏi <code>/v1/models</code>, tự sinh Combo đan xen nhiều Provider và thống kê token tiết kiệm được.</sub></p>
    </td>
    <td width="50%" valign="top">
      <img src="./assets/readme/ui-providers.png" alt="Kho Nguồn Miễn Phí & Quét Local LLM" width="100%" />
      <p align="center"><strong>Kho Free-Tier Cloud &amp; Quét Local LLM</strong><br/><sub>Mẫu cài sẵn 1-chạm cho NVIDIA NIM, OpenRouter <code>:free</code>, Groq, Cerebras, Codestral kèm quét tự động Ollama / LM Studio / vLLM nội bộ.</sub></p>
    </td>
  </tr>
</table>

---

## ⚡ Khởi chạy nhanh trong 60 giây

### Cách 1: Biên dịch trực tiếp từ mã nguồn (macOS / Linux / Windows)

> **Yêu cầu:** Go `1.26+` (giao diện Web trong `internal/onehubui/dist` đã được đóng gói sẵn, không cần cài Node.js nếu bạn không sửa thư mục `web/`).

```bash
# 1. Tải mã nguồn về máy
git clone https://github.com/huyngo92/9router.git onehub-proxy
cd onehub-proxy

# 2. Biên dịch thành 1 file chạy duy nhất
go build -o onehub-proxy ./cmd/server

# 3. Tạo file cấu hình từ mẫu gọn nhẹ
cp config.simple.yaml config.yaml

# 4. Khởi động máy chủ
./onehub-proxy --config config.yaml
```

Mở trình duyệt tại **`http://127.0.0.1:8317/ui/`** và nhập `management.secret-key` trong `config.yaml` để đăng nhập bảng điều khiển.

### Cách 2: Chạy bằng Docker Compose

```bash
docker compose up -d --build
```

### Cách 3: Tự động Build & Deploy CI/CD lên Render (GitHub Actions)

Dự án đã tích hợp sẵn **[`render.yaml`](./render.yaml)**, **[`Dockerfile`](./Dockerfile)** đa tầng và pipeline **[GitHub Actions CI/CD](./.github/workflows/ci.yml)** 3 bước (`Kiểm thử Go + Web UI` → `Đóng gói Image lên GHCR` → `Tự động Deploy lên Render`):

1. **Khởi tạo dịch vụ trên Render**:
   - **Cách A — Dùng Blueprint 1-Click**: Bấm **[Deploy lên Render](https://render.com/deploy?repo=https://github.com/huyngo92/9router)** (hoặc vào *Render Dashboard → New → Blueprint*). Render tự cấu hình sẵn `PORT=10000`, `/healthz`, `MANAGEMENT_PASSWORD` và `ONEHUB_API_KEY`.
   - **Cách B — Kéo Image dựng sẵn từ GHCR (Khuyên dùng cho gói Free)**: Trên Render chọn **Deploy an existing image from a registry** → điền `ghcr.io/huyngo92/9router:latest` (nhờ GitHub Actions đã biên dịch sẵn, Render chỉ mất ~12 giây để lên sóng và không bao giờ tràn RAM lúc build!).
2. **Kích hoạt tự động Deploy từ GitHub Actions** *(Vào GitHub Repo → Settings → Secrets and variables → Actions)*:
   - Cách đơn giản nhất: Thêm 1 Secret **`RENDER_DEPLOY_HOOK_URL`** *(lấy tại Render → Service → Settings → Deploy Hook, đồng thời tắt Auto-Deploy mặc định trên Render để chỉ deploy khi CI xanh)*.
   - Hoặc theo dõi tiến trình live trực tiếp trên GitHub: Thêm cặp Secret **`RENDER_API_KEY`** + **`RENDER_SERVICE_ID`**.
   - *(Tuỳ chọn)* Thêm **`RENDER_SERVICE_URL`** (ví dụ `https://onehub-proxy.onrender.com`) để GitHub Actions tự kiểm tra `/healthz` sau mỗi lần phát hành.

---

## 🔥 Điểm nhấn Công nghệ

### 1. Ghép đa Provider & Auto-Combo (`auto-*`)

Bạn có 3 cách ghép nhiều nhà cung cấp để chia tải và chống đứt quãng:

1. **Auto-Combo tự động** (tự làm mới mỗi khi Health Guard quét xong):
   - `auto-roll`: Xoay vòng qua tất cả model sống, đan xen các nhà cung cấp (`Provider A → Provider B → Provider C`).
   - `auto-smart`: Ưu tiên model mạnh nhất còn hạn mức, tự hạ xuống model nhanh khi quá tải.
   - `auto-strong` / `auto-balanced` / `auto-fast`: Nhóm theo phân khúc sức mạnh & tốc độ.
2. **Tạo Combo tuỳ chỉnh trên giao diện Web** (`#/optimizer` hoặc `#/models`).
3. **Gộp trực tiếp ngay trong tên `model` khi gọi API** bằng dấu `|` và ghim nhà cung cấp bằng `@provider`:

```bash
curl http://127.0.0.1:8317/v1/chat/completions \
  -H "Authorization: Bearer sk-onehub-khoa-cua-ban" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "claude-sonnet-4-5|deepseek-r1@nvidia-nim|llama-3.3-70b-versatile@groq|qwen2.5-coder:14b@ollama",
    "stream": true,
    "messages": [
      {"role": "user", "content": "Tối ưu hàm xử lý HTTP này giúp tôi."}
    ]
  }'
```

### 2. Health Guard — Tự kiểm tra & Dọn sạch Model chết

- **Quét chủ động định kỳ**: Gửi gói kiểm tra siêu nhẹ (`max_tokens: 1`) trên nền để xác thực từng model.
- **Cầu chì tự ngắt thụ động**: Khi model gặp lỗi liên tiếp lúc chạy thật (`404`, `401/403`, `5xx`), hệ thống tự động cách ly tạm thời.
- **Làm sạch `/v1/models` & `/v1beta/models`**: Tự ẩn mọi model chết khỏi danh sách trả về cho IDE/CLI.
- **Xoá vĩnh viễn khỏi `config.yaml` chỉ với 1 nút bấm** ngay trên màn hình `#/models` hoặc `#/optimizer`.

### 3. Nén Token RTK + Prompt Cache + SQLite Exact Cache

- Rút gọn **20% – 60% token** đầu ra của các công cụ dòng lệnh (`git status`, `git diff`, `go test`, `pytest`, log terminal chứa mã ANSI) mà vẫn giữ nguyên thông tin lỗi quan trọng.
- Tự động gắn `cache_control: {"type": "ephemeral"}` giúp giảm tới **90% phí đọc lại ngữ cảnh** trên Anthropic Claude.
- Trả kết quả tức thì `<1 ms` từ **SQLite Exact Cache** với các truy vấn lặp lại có `temperature = 0`.

---

## 🔌 Kết nối Công cụ Lập trình AI

Sử dụng ngay bộ lệnh tắt tiện lợi trong `scripts/onehub-env.sh` mà không làm ảnh hưởng cấu hình gốc trên máy:

```bash
export ONEHUB_API_KEY="sk-onehub-khoa-cua-ban"
export ONEHUB_URL="http://127.0.0.1:8317"
source ./scripts/onehub-env.sh

oh-claude                  # Chạy Claude Code qua bộ định tuyến phân tầng
oh-claude auto-smart       # Chạy Claude Code với Combo đa Provider
oh-codex auto-strong       # Chạy OpenAI Codex CLI qua /v1/responses
oh-gemini                  # Chạy Gemini CLI qua /v1beta
oh-aider auto-roll         # Chạy Aider xoay vòng qua mọi model sống
oh-opencode                # Chạy OpenCode CLI
```

Xem thêm hướng dẫn cấu hình chi tiết cho từng IDE, OAuth Kiro AWS và quản trị nâng cao tại **[📖 HUONG_DAN.md](./HUONG_DAN.md)**.

---

## 📈 Lịch sử Star

<div align="center">
  <a href="https://star-history.com/#huyngo92/9router&Date">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=huyngo92/9router&type=Date&theme=dark" />
      <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=huyngo92/9router&type=Date" />
      <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=huyngo92/9router&type=Date" width="100%" />
    </picture>
  </a>
</div>

---

## 📄 Giấy phép

Phát hành theo giấy phép [MIT License](./LICENSE).
