# Hướng dẫn sử dụng ONEhub Proxy

ONEhub Proxy gom nhiều nguồn AI về **một địa chỉ duy nhất**:

- Tài khoản thuê bao: Claude Pro/Max, ChatGPT Plus/Pro (Codex), Google (Gemini/Antigravity), Kiro (AWS Builder ID / Google / GitHub / SSO), Grok, Kimi…
- API key trả phí: OpenAI, Anthropic, Gemini, xAI, và mọi API chuẩn OpenAI (OpenRouter, DeepSeek, Groq, Ollama…)

Sau đó, mọi công cụ (Claude Code, Codex CLI, Gemini CLI, Cursor, Cline, SDK Python/Node…) chỉ cần trỏ về
`http://127.0.0.1:8317` là dùng được, kể cả khi bạn gọi model của hãng này qua chuẩn API của hãng khác.

Toàn bộ chạy trong **một file chạy duy nhất**, kèm sẵn giao diện web. Không cần Docker.

---

## Mục lục

1. [Cài đặt lần đầu](#1-cài-đặt-lần-đầu)
2. [Mở giao diện quản lý](#2-mở-giao-diện-quản-lý)
3. [Thêm nguồn model](#3-thêm-nguồn-model)
4. [Tạo khoá truy cập](#4-tạo-khoá-truy-cập)
   - [4b. Kiểm tra và chọn model](#4b-kiểm-tra-và-chọn-model)
   - [4c. Xem hạn mức (quota)](#4c-xem-hạn-mức-quota)
5. [Kết nối công cụ](#5-kết-nối-công-cụ)
6. [Chạy nền tự khởi động](#6-chạy-nền-tự-khởi-động)
7. [Chạy trên VPS / máy chủ từ xa](#7-chạy-trên-vps--máy-chủ-từ-xa)
8. [Mẹo sử dụng](#8-mẹo-sử-dụng)
9. [Xử lý sự cố](#9-xử-lý-sự-cố)
10. [Dành cho nhà phát triển](#10-dành-cho-nhà-phát-triển)

---

## 1. Cài đặt lần đầu

### Yêu cầu

| Thành phần | Phiên bản | Ghi chú |
| --- | --- | --- |
| Go | 1.26 trở lên | Bắt buộc để build. Cài: `brew install go` (macOS) hoặc tải tại go.dev/dl |
| Node.js | 18 trở lên | **Chỉ cần khi sửa giao diện.** Giao diện đã build sẵn trong `internal/onehubui/dist` |

### Build

```bash
cd ONEhubProxy
make build          # tạo file ./onehub-proxy
```

Không có `make` (Windows)?

```powershell
go build -o onehub-proxy.exe ./cmd/server
```

> Lần build đầu tiên sẽ tải thư viện Go, mất khoảng 1–2 phút.

### Tạo file cấu hình

```bash
cp config.simple.yaml config.yaml
```

Mở `config.yaml` và **đổi mật khẩu quản lý**:

```yaml
management:
  secret-key: "mat-khau-manh-cua-ban"   # dùng để đăng nhập giao diện web
```

Mật khẩu sẽ được tự động mã hoá (hash) và ghi đè vào file ở lần chạy đầu tiên, nên sau đó trong file không còn
mật khẩu gốc. Hãy ghi nhớ nó.

Khoá truy cập (`access.api-keys`) có thể để nguyên giá trị mẫu `your-api-key-1`: server sẽ khoá API cho tới khi bạn
đổi nó ở bước 4, nên không có nguy cơ ai đó dùng khoá mẫu.

### Chạy

```bash
./onehub-proxy                         # dùng ./config.yaml trong thư mục hiện tại
./onehub-proxy --config /duong/dan/config.yaml
```

Thấy dòng log có `API server started` là đã chạy. Dừng bằng `Ctrl + C`.

---

## 2. Mở giao diện quản lý

Mở trình duyệt tới **http://127.0.0.1:8317** (tự chuyển tới `/ui/`), nhập mật khẩu `secret-key` ở trên.

| Trang | Dùng để |
| --- | --- |
| **Tổng quan** | Xem trạng thái, Base URL để copy, danh sách model đang dùng được, lệnh `curl` thử nhanh |
| **Tài khoản OAuth** | Đăng nhập tài khoản thuê bao, bật/tắt, xoá, tải lên/tải về file tài khoản |
| **API key nhà cung cấp** | Thêm API key trả phí hoặc API chuẩn OpenAI bất kỳ, lấy danh sách model từ nhà cung cấp |
| **Model** | Model theo từng nhà cung cấp, gợi ý nên dùng model nào, kiểm tra model có chạy được không |
| **Hạn mức** | Mỗi tài khoản thuê bao đã dùng bao nhiêu % và khi nào reset |
| **Khoá truy cập** | Tạo khoá cho từng người/ứng dụng, chia nhóm, gắn tag, bật/tắt, xem lưu lượng |
| **Cấu hình** | Các tuỳ chọn thường dùng (xoay vòng, thử lại, proxy mạng, log) và sửa trực tiếp `config.yaml` |
| **Nhật ký** | Xem log server theo thời gian thực |
| **Hướng dẫn** | Đoạn cấu hình mẫu cho từng công cụ, đã điền sẵn địa chỉ server của bạn |

Mọi thay đổi trên giao diện được ghi vào `config.yaml` và **áp dụng ngay**, không cần khởi động lại.

---

## 3. Thêm nguồn model

Bạn cần ít nhất một nguồn. Có thể kết hợp nhiều nguồn cùng lúc.

### Cách A — Tài khoản thuê bao (OAuth)

1. Vào **Tài khoản OAuth**, bấm vào nhà cung cấp, ví dụ **Claude** hoặc **OpenAI Codex**.
2. Một tab mới mở trang đăng nhập chính thức của hãng. Đăng nhập và đồng ý.
3. Quay lại giao diện: hộp thoại báo **Đăng nhập thành công** và tài khoản xuất hiện trong danh sách.

Với Grok (xAI), hộp thoại hiển thị **mã xác nhận**: nhập mã đó trên trang của xAI.

Với **Kiro (AWS CodeWhisperer)**: bấm nút **Thêm Kiro** ở trang **Tài khoản OAuth**. Lần đầu tiên, hệ thống sẽ tự động tải và kích hoạt plugin Kiro chính thức chỉ với một cú nhấp. Sau đó bạn có thể chọn đăng nhập bằng **AWS Builder ID**, **Google / GitHub**, **AWS IAM Identity Center (SSO)** hoặc đọc thẳng file `~/.kiro/kiro-auth-token.json` từ Kiro IDE.

Thêm nhiều tài khoản cùng loại để **xoay vòng**: khi một tài khoản chạm giới hạn, proxy tự chuyển sang tài khoản khác.

Không muốn dùng giao diện? Đăng nhập bằng dòng lệnh:

```bash
./onehub-proxy --claude-login
./onehub-proxy --codex-login            # hoặc --codex-device-login nếu không mở được trình duyệt
./onehub-proxy --antigravity-login
./onehub-proxy --xai-login
./onehub-proxy --kimi-login | --kimi-ai-login | --meta-login | --devin-login | --copilot-login
```

Thêm `--no-browser` để chỉ in ra đường dẫn đăng nhập thay vì tự mở trình duyệt.

File tài khoản được lưu trong thư mục `oauth.auth-dir` (mặc định `~/.onehub-proxy`). Có thể chép các file `.json`
này sang máy khác rồi dùng nút **Tải lên file .json** để chuyển tài khoản.

### Cách B — API key

1. Vào **API key nhà cung cấp**, chọn tab phù hợp:
   - **OpenAI tương thích**: OpenRouter, DeepSeek, Groq, Together, Ollama, LM Studio…
   - **Gemini API**, **Anthropic Claude**, **OpenAI (Codex)**, **xAI Grok**, **Meta Muse**: API key chính hãng
2. Bấm **+ Thêm nhóm** và điền:
   - **Tên nhóm**: tên bất kỳ, ví dụ `openrouter`
   - **Base URL**: bắt buộc với OpenAI tương thích (ví dụ `https://openrouter.ai/api/v1`), các loại khác để trống
   - **API key**: mỗi dòng một key (nhiều key sẽ được xoay vòng)
   - **Model**: mỗi dòng một model. Viết `ten-goc = ten-ngan` để đặt tên gọi tắt, ví dụ
     `deepseek/deepseek-chat = deepseek`. Với OpenAI tương thích, cần khai báo ít nhất một model.
3. Bấm **Lưu**. Model mới xuất hiện ngay ở trang **Tổng quan**.

Ví dụ cấu hình tương đương trong `config.yaml`:

```yaml
api-keys:
  openai-compatibility:
    - name: openrouter
      base-url: https://openrouter.ai/api/v1
      keys:
        - api-key: sk-or-v1-xxxxxxxx
      models:
        - name: deepseek/deepseek-chat
          alias: deepseek
```

Các tuỳ chọn nâng cao (header tuỳ chỉnh, proxy riêng cho từng key, ưu tiên, loại trừ model…) được giải thích
trong `config.example.yaml`, mục `api-keys`. Có thể sửa chúng bằng nút **Sửa JSON nâng cao**.

---

## 4. Tạo khoá truy cập

Khoá truy cập là "mật khẩu" mà **ứng dụng hoặc người dùng của bạn** dùng để gọi proxy. Nó **không phải** API key
của OpenAI hay Anthropic. Khi chia sẻ proxy cho nhiều người, hãy tạo **mỗi người (hoặc mỗi ứng dụng) một khoá**
để theo dõi lưu lượng và thu hồi riêng.

### Tạo khoá

1. Vào **Khoá truy cập**, bấm **+ Tạo khoá**.
2. Điền thông tin:
   - **Tên khoá**: ai hoặc cái gì dùng khoá này, ví dụ `Minh – laptop`, `Bot Telegram`
   - **Nhóm**: gom các khoá liên quan, ví dụ `Team Dev`, `Gia đình`, `Khách hàng A`. Gõ tên mới hoặc chọn nhóm có sẵn.
   - **Tag**: nhãn tự do để lọc, ví dụ `dev`, `trial`, `bot`. Gõ rồi bấm Enter, hoặc bấm vào tag gợi ý.
   - **Ghi chú**: tuỳ ý, ví dụ `dùng thử tới hết tháng 12`
   - **Khoá tuỳ chỉnh**: để trống để hệ thống tạo khoá ngẫu nhiên an toàn (dạng `sk-onehub-…`)
3. Bấm **Tạo khoá**. Hộp thoại hiện sẵn **thông tin chia sẻ** (API key, Base URL, lệnh cho Claude Code). Bấm
   **Sao chép** rồi gửi cho người dùng.

Nếu người nhận dùng máy khác, thay `127.0.0.1:8317` trong thông tin chia sẻ bằng địa chỉ LAN hoặc tên miền của server
(xem mục 7).

### Quản lý

| Muốn | Làm |
| --- | --- |
| Tạm ngưng một người | Gạt công tắc trên dòng của khoá. Khoá bị tắt nhận lỗi `403 API key disabled` ngay lập tức, bật lại là dùng tiếp |
| Tạm ngưng cả nhóm | Bấm **Tắt cả nhóm** ở đầu nhóm |
| Thu hồi vĩnh viễn | Bấm **Xoá** (xoá luôn thống kê) |
| Đổi tên, nhóm, tag, ghi chú | Bấm **Sửa** |
| Tìm khoá | Ô tìm kiếm (theo tên, nhóm, tag, ghi chú), bộ lọc nhóm, hoặc bấm vào tag |
| Xem ai dùng nhiều | Chọn **Sắp xếp: Nhiều token nhất** hoặc **Dùng gần nhất** |
| Gửi lại thông tin cho người dùng | Bấm **Chép để chia sẻ** trên dòng của khoá |

### Lưu lượng

Mỗi dòng hiển thị số lượt gọi và token **hôm nay**, biểu đồ 14 ngày, và thời điểm dùng gần nhất. Bấm vào tên khoá để
xem chi tiết: tổng lượt và token (30 ngày và từ đầu), token vào/ra, tỉ lệ lỗi, biểu đồ 30 ngày, và lưu lượng **theo
từng model**. Nút **Đặt lại thống kê** đưa các số đếm của khoá về 0.

Lưu ý:
- Mỗi lần proxy gọi tới nhà cung cấp được tính là một lượt. Nếu một request phải thử lại với tài khoản khác, mỗi lần
  thử đều được đếm, và những lần thất bại được tính vào số lỗi.
- Thống kê theo ngày được giữ 60 ngày gần nhất. Tổng cộng thì giữ mãi cho tới khi bạn đặt lại.
- Thống kê được ghi xuống đĩa mỗi 10 giây. Nếu server bị tắt đột ngột, có thể mất tối đa 10 giây số liệu gần nhất.

### Lưu ở đâu

- Bản thân các khoá vẫn nằm trong `config.yaml` (mục `access.api-keys`), nên mọi công cụ cũ vẫn hoạt động.
- Tên, nhóm, tag, ghi chú, trạng thái bật/tắt và thống kê nằm trong `onehub-keys.json`, **cùng thư mục với
  `config.yaml`**. Khi sao lưu, hãy chép cả file này.
- Khoá thêm trực tiếp vào `config.yaml` sẽ hiện trong mục **Chưa phân nhóm** với tên **Chưa đặt tên**. Bấm **Sửa** để đặt
  tên cho nó.

## 4b. Kiểm tra và chọn model

### Trang Model

Trang **Model** liệt kê model theo **từng nhà cung cấp** (Claude, OpenAI Codex, Gemini, từng nhóm API key…), kèm số
nguồn (tài khoản/khoá) phục vụ mỗi model.

**Gợi ý.** Đầu mỗi nhà cung cấp có 3 ô gợi ý:

| Ô | Dùng cho | Nhận biết qua tên model |
| --- | --- | --- |
| **Mạnh nhất** | Việc khó, code lớn, suy luận sâu | opus, fable, pro, max, astra, ultra, reasoner… |
| **Cân bằng** | Dùng hằng ngày | sonnet, sol, và các model còn lại |
| **Nhanh & tiết kiệm** | Việc nhỏ, phản hồi nhanh, ít tốn hạn mức | haiku, flash, mini, nano, lite, luna… |

Trong mỗi nhóm, model mới nhất được ưu tiên. Model đã kiểm tra thành công được ưu tiên hơn, còn model kiểm tra
thất bại sẽ không bao giờ được gợi ý. Đây là gợi ý tự động dựa trên quy ước đặt tên, không phải bảng xếp hạng chính
thức. Bấm **Chép** để lấy đúng tên model dán vào ứng dụng.

**Kiểm tra.** Bấm **Kiểm tra** trên một model, hoặc **Kiểm tra danh sách** để thử cả loạt (2 model cùng lúc).
Kết quả hiện ngay trên dòng:
- `✓ 850 ms`: model chạy được. Di chuột vào để xem câu trả lời mẫu và tên model thực mà nhà cung cấp dùng.
- `✗ 404 · …`: lỗi kèm lý do (sai tên model, hết hạn mức, key hỏng…).

Mỗi lần kiểm tra gửi một câu hỏi rất ngắn (tối đa 16 token trả lời) qua **đúng đường đi** mà ứng dụng của bạn dùng,
nên nó phản ánh chính xác việc model có dùng được qua proxy hay không, và **có tính vào hạn mức**. Dùng ô
**Kiểm tra bằng** để thử trên một tài khoản/khoá cụ thể, ví dụ để tìm tài khoản nào đang hỏng. Để **tự động** thì
proxy chọn tài khoản như với request thường.

Kết quả kiểm tra được lưu trên trình duyệt của bạn. Bấm **Xoá kết quả** để làm lại từ đầu.

### Lấy model từ nhà cung cấp khi thêm API key

Khi thêm hoặc sửa một nhóm ở **API key nhà cung cấp**, sau khi điền Base URL và API key, bấm
**Lấy model từ nhà cung cấp**. ONEhub hỏi thẳng API của nhà cung cấp và hiện danh sách model:
- Ô tìm kiếm và tuỳ chọn **Chỉ model chat** (ẩn model embedding, tạo ảnh, giọng nói…)
- **Gợi ý**: model mới nhất của mỗi hãng ở mỗi nhóm (mạnh / cân bằng / nhanh). Với OpenRouter và các router tương tự,
  bạn sẽ có gợi ý cho từng hãng (OpenAI, Anthropic, Google…). Bấm **Chọn tất cả gợi ý** hoặc tick từng model.
- Bấm **Thêm N model** để đưa các model đã chọn vào ô Model, rồi **Lưu**.

Sau khi lưu, sang trang **Model** để kiểm tra các model vừa thêm.

## 4c. Xem hạn mức (quota)

Trang **Hạn mức** cho biết mỗi tài khoản thuê bao đã dùng bao nhiêu và khi nào được reset.

| Nhà cung cấp | Hiển thị | Nguồn dữ liệu |
| --- | --- | --- |
| **Claude** (Pro/Max) | % đã dùng của cửa sổ 5 giờ, 7 ngày, 7 ngày riêng Opus/Sonnet, extra usage | Hỏi trực tiếp Anthropic; và tự ghi nhận từ header của mỗi request |
| **OpenAI Codex** (Plus/Pro) | Gói đang dùng, % đã dùng cửa sổ ngắn hạn (5 giờ) và dài hạn (7 ngày), các giới hạn phụ, credit | Hỏi trực tiếp ChatGPT; và tự ghi nhận từ header của mỗi request |
| **Gemini / Antigravity** | % hạn mức **còn lại của từng model** và giờ reset; số dư Google One AI credits | Hỏi trực tiếp Google |
| Devin | % đã dùng | Tự ghi nhận từ header |

Cách dùng:
- Bấm **Kiểm tra** trên một thẻ, hoặc **Kiểm tra tất cả** (lọc theo nhà cung cấp bằng các nút phía trên). Phép kiểm tra
  dùng token của chính tài khoản đó để hỏi nhà cung cấp. Đây là truy vấn thông tin, **không tốn hạn mức**.
- Màu thanh: xanh dưới 70%, vàng từ 70%, đỏ từ 90% đã dùng. Nhãn **Đã chạm giới hạn** nghĩa là tài khoản đang bị nhà
  cung cấp chặn tới giờ reset.
- Dòng "Ghi nhận từ request" nghĩa là số liệu lấy từ request gần nhất đi qua proxy, không cần bấm kiểm tra. Dòng
  "Kiểm tra … trước" là kết quả lần hỏi trực tiếp gần nhất. Kết quả được nhớ trên trình duyệt của bạn.
- Nếu nhà cung cấp yêu cầu xác minh tài khoản khi kiểm tra, thẻ cảnh báo (xem mục 9) sẽ hiện ngay trên tài khoản đó.

## 5. Kết nối công cụ

Trong các ví dụ dưới đây, thay `<KHOA>` bằng khoá truy cập ở bước 4. Trang **Hướng dẫn** trong giao diện có sẵn các
đoạn này với địa chỉ server của bạn.

| Chuẩn API | Base URL |
| --- | --- |
| OpenAI (Chat Completions / Responses) | `http://127.0.0.1:8317/v1` |
| Anthropic (Messages) | `http://127.0.0.1:8317` |
| Gemini | `http://127.0.0.1:8317` (đường dẫn `/v1beta/...`) |

### Claude Code

```bash
export ANTHROPIC_BASE_URL=http://127.0.0.1:8317
export ANTHROPIC_AUTH_TOKEN=<KHOA>
claude
```

Muốn Claude Code chạy model khác (ví dụ GPT qua tài khoản Codex): thêm `export ANTHROPIC_MODEL=<ten-model>`.

### OpenAI Codex CLI

Thêm vào `~/.codex/config.toml`:

```toml
model_provider = "onehub"
model = "gpt-5"

[model_providers.onehub]
name = "ONEhub Proxy"
base_url = "http://127.0.0.1:8317/v1"
env_key = "ONEHUB_API_KEY"
wire_api = "responses"
```

```bash
export ONEHUB_API_KEY=<KHOA>
codex
```

### Gemini CLI

```bash
export GOOGLE_GEMINI_BASE_URL=http://127.0.0.1:8317
export GEMINI_API_KEY=<KHOA>
gemini
```

### Cursor, Cline, Continue, Open WebUI, LobeChat…

Chọn nhà cung cấp kiểu **OpenAI Compatible**, Base URL `http://127.0.0.1:8317/v1`, API key `<KHOA>`, rồi nhập tên
model lấy từ trang **Tổng quan**.

### Python

```python
from openai import OpenAI

client = OpenAI(base_url="http://127.0.0.1:8317/v1", api_key="<KHOA>")
r = client.chat.completions.create(
    model="gpt-5",
    messages=[{"role": "user", "content": "Xin chào"}],
)
print(r.choices[0].message.content)
```

### Kiểm tra nhanh bằng curl

```bash
curl http://127.0.0.1:8317/v1/models -H "Authorization: Bearer <KHOA>"
```

---

## 6. Chạy nền tự khởi động

Đặt file chạy và `config.yaml` vào một thư mục cố định, ví dụ `~/onehub` (macOS) hoặc `/opt/onehub` (Linux).

### macOS (launchd)

Tạo file `~/Library/LaunchAgents/local.onehub.proxy.plist` và thay `TEN_USER` bằng tên người dùng của bạn:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>local.onehub.proxy</string>
  <key>ProgramArguments</key>
  <array>
    <string>/Users/TEN_USER/onehub/onehub-proxy</string>
    <string>--config</string>
    <string>/Users/TEN_USER/onehub/config.yaml</string>
  </array>
  <key>WorkingDirectory</key><string>/Users/TEN_USER/onehub</string>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>/Users/TEN_USER/onehub/onehub.log</string>
  <key>StandardErrorPath</key><string>/Users/TEN_USER/onehub/onehub.log</string>
</dict>
</plist>
```

```bash
launchctl load ~/Library/LaunchAgents/local.onehub.proxy.plist     # bật
launchctl unload ~/Library/LaunchAgents/local.onehub.proxy.plist   # tắt
```

### Linux (systemd)

Tạo file `/etc/systemd/system/onehub.service`:

```ini
[Unit]
Description=ONEhub Proxy
After=network-online.target

[Service]
User=onehub
WorkingDirectory=/opt/onehub
ExecStart=/opt/onehub/onehub-proxy --config /opt/onehub/config.yaml
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

```bash
sudo useradd -r -s /usr/sbin/nologin onehub && sudo chown -R onehub /opt/onehub
sudo systemctl daemon-reload
sudo systemctl enable --now onehub
journalctl -u onehub -f          # xem log
```

### Windows

Cách đơn giản nhất là dùng Task Scheduler: tạo task chạy `onehub-proxy.exe --config C:\onehub\config.yaml`
với trigger **At log on**. Hoặc dùng NSSM (`nssm install ONEhub C:\onehub\onehub-proxy.exe`).

---

## 7. Chạy trên VPS / máy chủ từ xa

1. Trong `config.yaml`:

   ```yaml
   server:
     host: ""              # lắng nghe trên mọi địa chỉ
   management:
     allow-remote: true    # cho phép mở giao diện từ máy khác
     secret-key: "mat-khau-that-manh"
   ```

2. **Nên đặt sau HTTPS** (Caddy là cách nhanh nhất):

   ```
   proxy.ten-mien-cua-ban.com {
       reverse_proxy 127.0.0.1:8317
   }
   ```

   Khi dùng reverse proxy, có thể giữ `host: "127.0.0.1"` để không mở cổng 8317 ra Internet.

3. **Đăng nhập OAuth từ xa**: sau khi đăng nhập trên trang của hãng, trình duyệt sẽ chuyển tới một địa chỉ dạng
   `http://localhost:54545/callback?code=...` và báo lỗi không kết nối được. Đó là bình thường. Hãy chép **toàn
   bộ** địa chỉ trên thanh URL, mở mục **"Server chạy trên máy khác (VPS)?"** trong hộp thoại đăng nhập, dán vào
   và bấm **Gửi**.

   Cách khác: đăng nhập trên máy cá nhân, rồi tải file `.json` của tài khoản lên VPS bằng nút **Tải lên file .json**.

---

## 8. Mẹo sử dụng

- **Mức suy nghĩ (thinking)**: thêm hậu tố vào tên model, ví dụ `gpt-5(high)`, `gpt-5(low)`,
  `claude-sonnet-5-5(16384)`.
- **Chọn nhóm cụ thể**: đặt **Prefix** cho một nhóm API key (ví dụ `or`) rồi gọi model `or/deepseek`.
- **Xoay vòng hay dùng lần lượt**: **Cấu hình → Chiến lược chọn tài khoản**.
  - *Xoay vòng*: chia đều tải cho các tài khoản.
  - *Fill-first*: dùng hết hạn mức tài khoản đầu rồi mới chuyển sang tài khoản tiếp theo.
- **Giữ phiên trên cùng tài khoản**: bật khi dùng Claude Code hoặc Codex để tận dụng prompt cache.
- **Mạng bị chặn**: đặt **Proxy ra ngoài** (`socks5://…` hoặc `http://…`) trong trang Cấu hình.
- **Sao lưu**: vào **Cấu hình → Dữ liệu & Sao lưu** để xuất file JSON/SQLite, hoặc chép `config.yaml`, `onehub-data.db`, `onehub-keys.json` (cùng thư mục) và thư mục `auth-dir` (mặc định `~/.onehub-proxy`). Đảm bảo không commit `config.yaml` hay `onehub-data.db` lên Git.

---

## 9. Xử lý sự cố

| Hiện tượng | Cách xử lý |
| --- | --- |
| Giao diện báo "Management API đang tắt" | Chưa đặt `management.secret-key` trong `config.yaml`. Đặt rồi khởi động lại |
| "Bị từ chối: remote management disabled" | Bạn mở giao diện từ máy khác. Bật `management.allow-remote: true` |
| "IP banned due to too many failed attempts" | Nhập sai mật khẩu nhiều lần. Chờ hết thời gian khoá hoặc khởi động lại server |
| Quên mật khẩu quản lý | Sửa `management.secret-key` trong `config.yaml` thành mật khẩu mới (dạng chữ thường), rồi khởi động lại |
| Client nhận lỗi `unsafe_example_api_key` | Vẫn còn khoá mẫu `your-api-key-…`. Xoá nó ở trang Khoá truy cập |
| Client nhận `401` | Sai khoá truy cập, hoặc client gửi khoá sai header. Dùng `Authorization: Bearer <KHOA>` |
| Client nhận `403 API key disabled` | Khoá đang bị tắt. Bật lại ở trang Khoá truy cập |
| Danh sách model trống | Chưa có tài khoản/API key nào, hoặc tất cả đang bị tắt |
| Không biết model nào dùng được | Vào trang **Model**, bấm **Kiểm tra danh sách** ở nhà cung cấp đó |
| Model báo lỗi khi kiểm tra | Đọc lý do bên cạnh dấu ✗. Thử chọn tài khoản khác ở ô **Kiểm tra bằng** để xem lỗi do model hay do tài khoản |
| Tài khoản hiện "Cần đăng nhập lại" | Phiên đăng nhập hết hạn. Bấm **Đăng nhập lại** trên dòng đó |
| Tài khoản hiện "Tạm nghỉ" | Đã chạm giới hạn (429). Proxy sẽ tự dùng lại sau thời gian chờ |
| Kiểm tra model báo `Verify your account to continue` (403, rồi 503) | Google yêu cầu xác minh tài khoản. Ở trang **Tài khoản OAuth** (hoặc Tổng quan) có thẻ cảnh báo: bấm **Xác minh tài khoản ↗**, đăng nhập đúng tài khoản đó và làm theo hướng dẫn (thường là xác minh số điện thoại), rồi bấm **Đã xử lý, thử lại**. Mã 503 ở các lần sau chỉ là do proxy tạm ngưng dùng tài khoản trong lúc chờ bạn xác minh |
| Tài khoản tạm nghỉ mà bạn đã xử lý xong nguyên nhân | Bấm **Thử lại ngay** trên dòng tài khoản để proxy dùng lại ngay, không phải chờ hết thời gian |
| Cổng 8317 đã bị dùng | Đổi `server.port` trong `config.yaml` |
| Trang Nhật ký trống | Bấm **Bật ghi log** (cần `observability.logs.logging-to-file: true`) |

Cần thêm chi tiết? Bật **Chế độ debug** trong trang Cấu hình rồi xem trang Nhật ký.

---

## 10. Dành cho nhà phát triển

### Cấu trúc

```
ONEhubProxy/
├── cmd/server/            # điểm khởi động server
├── internal/              # lõi proxy (Go): định tuyến, OAuth, dịch giao thức…
│   └── onehubui/          # phục vụ giao diện web đã nhúng vào binary (go:embed)
│       └── dist/          # giao diện đã build (được commit sẵn)
├── web/                   # mã nguồn giao diện: Vite + React + TypeScript, CSS thuần
├── sdk/                   # SDK Go để nhúng proxy vào ứng dụng khác
├── config.simple.yaml     # cấu hình tối giản để bắt đầu
├── config.example.yaml    # toàn bộ tuỳ chọn, có chú thích
└── Makefile
```

### Sửa giao diện

```bash
# Cửa sổ 1: chạy server
./onehub-proxy

# Cửa sổ 2: chạy giao diện ở chế độ dev (tự tải lại khi sửa code)
cd web && npm install && npm run dev
# mở http://localhost:5173/ui/
```

Dev server chuyển tiếp các lời gọi `/v8`, `/v1`, `/healthz` tới `http://127.0.0.1:8317`. Đổi địa chỉ bằng biến
`ONEHUB_SERVER=http://host:port npm run dev`.

Khi xong, build lại để nhúng vào binary:

```bash
make ui build       # = npm run build (ghi vào internal/onehubui/dist) + go build
```

Giao diện chỉ dùng Management API v8 (`/v8/management/...`), tài liệu ở `docs/management-api-v8.md`.

### Lệnh hữu ích

```bash
make test           # chạy toàn bộ test Go
make release        # build cho macOS / Linux / Windows vào thư mục dist/
gofmt -w .          # định dạng code Go
```

### Nguồn gốc

ONEhub Proxy được tách từ [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) (giấy phép MIT, xem
`LICENSE`). Những thay đổi chính so với bản gốc:

- Giao diện quản lý mới, gọn hơn, tiếng Việt, **nhúng sẵn trong binary** tại `/ui/`. Bản gốc tải panel quản lý
  từ GitHub khi chạy; tính năng đó đã được gỡ và `/management.html` giờ chuyển hướng sang `/ui/`.
- Mở `http://127.0.0.1:8317` bằng trình duyệt sẽ chuyển thẳng vào giao diện. API client vẫn nhận JSON như cũ.
- Gỡ toàn bộ phần Docker (Dockerfile, docker-compose, script build Docker, workflow phát hành dùng Docker).
- Thêm `Makefile`, `config.simple.yaml` và tài liệu này.

Tên module Go vẫn là `github.com/router-for-me/CLIProxyAPI/v8` để dễ cập nhật thay đổi từ bản gốc.
