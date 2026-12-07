import { ChangeEvent, DragEvent, useEffect, useMemo, useRef, useState } from 'react'
import {
  ApiError,
  BackupExportOptions,
  BackupImportOptions,
  ImportPreview,
  ImportSummary,
  deletePlugin,
  errorText,
  exportBackupJSON,
  exportBackupSQLite,
  exportBackupYAML,
  exportBackupZip,
  fmtBytes,
  getBackupStatus,
  getCloudSeed,
  getConfigPath,
  getKey,
  importBackupFiles,
  installStorePlugin,
  listPluginStore,
  listPlugins,
  mgmt,
  previewBackupFiles,
  putConfigPath,
  resolveOAuthUrl,
  setPluginItemEnabled,
  setPluginsGlobalEnabled,
} from '../api'
import { IconAlert, IconArrowUpRight, IconCheck, IconDatabase, IconDownload, IconRefresh, IconSliders, IconTrash, IconUpload } from '../icons'
import { Badge, Card, Empty, Modal, PageHeader, SearchField, SectionTitle, Segmented, Spinner, useLoad, useToast } from '../ui'

type Cfg = Record<string, any>

const get = (obj: Cfg | undefined, path: string) => path.split('.').reduce<any>((o, k) => (o == null ? undefined : o[k]), obj)

// Builds a nested object such as {routing: {retry: {"request-retry": 3}}} for PATCH /config.
const nest = (path: string, value: unknown) => path.split('.').reduceRight<unknown>((acc, k) => ({ [k]: acc }), value)

type CategoryId = 'all' | 'server' | 'routing' | 'requests' | 'compat' | 'oauth' | 'system'

type SelectValue = string | boolean

type Field =
  | { path: string; label: string; help: string; type: 'bool'; def?: boolean; danger?: boolean }
  | { path: string; label: string; help: string; type: 'number'; def: number; min?: number }
  | { path: string; label: string; help: string; type: 'text'; placeholder?: string; secret?: boolean }
  | { path: string; label: string; help: string; type: 'select'; options: { v: SelectValue; l: string }[]; def: SelectValue }

type SettingSection = {
  id: string
  category: Exclude<CategoryId, 'all'>
  title: string
  subtitle: string
  fields: Field[]
}

const CATEGORIES: { value: CategoryId; label: string }[] = [
  { value: 'all', label: 'Tất cả' },
  { value: 'routing', label: 'Định tuyến' },
  { value: 'server', label: 'Máy chủ & Quản trị' },
  { value: 'requests', label: 'Kết nối & Stream' },
  { value: 'compat', label: 'Client & Upstream' },
  { value: 'oauth', label: 'OAuth & Đa phương tiện' },
  { value: 'system', label: 'Nhật ký & Mở rộng' },
]

const SECTIONS: SettingSection[] = [
  {
    id: 'routing-core',
    category: 'routing',
    title: 'Định tuyến & Giữ phiên (Routing)',
    subtitle: 'Chiến lược chọn tài khoản, gắn phiên cố định cho prompt cache và hành vi chuyển đổi khi lỗi',
    fields: [
      {
        path: 'routing.strategy',
        label: 'Chiến lược chọn tài khoản',
        help: 'Cách proxy phân phối request giữa các tài khoản đủ điều kiện.',
        type: 'select',
        def: 'round-robin',
        options: [
          { v: 'round-robin', l: 'Xoay vòng đều (round-robin)' },
          { v: 'weighted-round-robin', l: 'Xoay vòng có trọng số (weighted-round-robin)' },
          { v: 'fill-first', l: 'Ưu tiên dùng hết tài khoản đầu (fill-first)' },
        ],
      },
      {
        path: 'routing.force-model-prefix',
        label: 'Bắt buộc khớp Prefix model',
        help: 'Khi bật, request không có prefix sẽ chỉ dùng các tài khoản không đặt prefix.',
        type: 'bool',
        def: false,
      },
      {
        path: 'routing.session-affinity',
        label: 'Giữ phiên trên cùng tài khoản (Session Affinity)',
        help: 'Gắn các lượt hội thoại cùng phiên vào một tài khoản cố định để tối ưu Prompt/KV Cache.',
        type: 'bool',
        def: false,
      },
      {
        path: 'routing.session-affinity-ttl',
        label: 'Thời gian giữ liên kết phiên (TTL)',
        help: 'Thời gian lưu ánh xạ phiên → tài khoản (ví dụ: 30m, 1h, 6h). Mặc định: 1h.',
        type: 'text',
        placeholder: '1h',
      },
      {
        path: 'routing.session-affinity-subagents',
        label: 'Subagent kế thừa tài khoản phiên cha',
        help: 'Cho phép tiến trình con (subagents) dùng chung tài khoản của phiên chính để tận dụng cache.',
        type: 'bool',
        def: true,
      },
      {
        path: 'routing.session-affinity-rebind-on',
        label: 'Chính sách đổi tài khoản khi phiên gặp lỗi',
        help: 'Chọn loại lỗi khiến phiên đang gắn cố định chuyển sang tài khoản mới.',
        type: 'select',
        def: 'any',
        options: [
          { v: 'any', l: 'Mọi lỗi tài khoản (any — mặc định)' },
          { v: 'quota', l: 'Chỉ lỗi hạn mức / xác thực 429, 401, 403 (quota)' },
          { v: 'never', l: 'Không bao giờ đổi sang tài khoản khác (never)' },
        ],
      },
    ],
  },
  {
    id: 'routing-retry',
    category: 'routing',
    title: 'Thử lại & Tạm nghỉ (Retry & Cooldown)',
    subtitle: 'Xử lý lỗi 429/5xx, giới hạn số vòng retry và thời gian nghỉ của tài khoản gặp sự cố',
    fields: [
      {
        path: 'routing.retry.request-retry',
        label: 'Số vòng thử lại bổ sung',
        help: 'Số vòng thử thêm qua các tài khoản khi gặp lỗi 403/408/429/500/502/503/504 (0 = tắt thử thêm vòng).',
        type: 'number',
        def: 3,
      },
      {
        path: 'routing.retry.max-retry-credentials',
        label: 'Số tài khoản tối đa mỗi vòng retry',
        help: 'Giới hạn số tài khoản khác nhau được thử trong một vòng (0 = thử tất cả tài khoản khả dụng).',
        type: 'number',
        def: 0,
      },
      {
        path: 'routing.retry.max-retry-interval',
        label: 'Thời gian chờ tối đa giữa các vòng retry (giây)',
        help: 'Số giây tối đa chờ tài khoản hết hạn tạm nghỉ để thử lại (0 = không chờ).',
        type: 'number',
        def: 30,
      },
      {
        path: 'routing.cooldown.disable-cooling',
        label: 'Tắt cơ chế tạm nghỉ toàn cục',
        help: 'Mặc định tài khoản chạm giới hạn (429) sẽ tạm nghỉ. Bật mục này để luôn gửi tiếp.',
        type: 'bool',
        def: false,
      },
      {
        path: 'routing.cooldown.save-cooldown-status',
        label: 'Lưu trạng thái tạm nghỉ xuống đĩa (.cds)',
        help: 'Giữ nguyên thời gian tạm nghỉ của tài khoản OAuth ngay cả khi khởi động lại server.',
        type: 'bool',
        def: false,
      },
      {
        path: 'routing.cooldown.transient-error-cooldown-seconds',
        label: 'Thời gian nghỉ khi lỗi tạm thời 5xx/408 (giây)',
        help: '0 = giữ mặc định 60 giây; -1 = không đưa vào trạng thái nghỉ khi gặp lỗi mạng/5xx tạm thời.',
        type: 'number',
        def: 0,
        min: -1,
      },
    ],
  },
  {
    id: 'server-core',
    category: 'server',
    title: 'Máy chủ HTTP, Nén & Lưu trữ cục bộ (Server)',
    subtitle: 'Giới hạn dung lượng request, nén phản hồi, thời gian đóng kết nối êm và mDNS LAN',
    fields: [
      {
        path: 'server.host',
        label: 'Địa chỉ lắng nghe (Host)',
        help: '"127.0.0.1" = chỉ máy này truy cập được; để trống "" = lắng nghe mọi giao diện mạng (LAN/VPS). Đổi cần khởi động lại.',
        type: 'text',
        placeholder: '127.0.0.1',
      },
      {
        path: 'server.port',
        label: 'Cổng lắng nghe (Port)',
        help: 'Cổng HTTP/HTTPS chính của proxy (mặc định 8317). Đổi cần khởi động lại.',
        type: 'number',
        def: 8317,
        min: 1,
      },
      {
        path: 'server.max-request-body-bytes',
        label: 'Giới hạn kích thước Request Body (bytes)',
        help: 'Từ chối request lớn hơn với mã HTTP 413. Đặt 0 để không giới hạn.',
        type: 'number',
        def: 0,
      },
      {
        path: 'server.shutdown-timeout',
        label: 'Thời gian chờ đóng kết nối khi tắt (giây)',
        help: 'Cho phép các request đang chạy hoàn tất tối đa N giây khi dừng/khởi động lại server (0 = đóng ngay).',
        type: 'number',
        def: 0,
      },
      {
        path: 'server.response-compression.enabled',
        label: 'Nén phản hồi HTTP / SSE (gzip, zstd)',
        help: 'Tự động nén dữ liệu trả về khi client hỗ trợ Accept-Encoding để giảm băng thông.',
        type: 'bool',
        def: true,
      },
      {
        path: 'server.response-compression.min-bytes',
        label: 'Ngưỡng kích thước tối thiểu để nén (bytes)',
        help: 'Phản hồi không stream nhỏ hơn ngưỡng này sẽ gửi nguyên bản không nén.',
        type: 'number',
        def: 1024,
      },
      {
        path: 'server.commercial-mode',
        label: 'Chế độ tải cao (Commercial Mode)',
        help: 'Giảm các middleware ghi nhận chi tiết trên từng request để tiết kiệm RAM khi chịu tải lớn.',
        type: 'bool',
        def: false,
      },
      {
        path: 'server.discovery.enabled',
        label: 'Quảng bá dịch vụ qua mạng LAN (mDNS / DNS-SD)',
        help: 'Phát tín hiệu _ai-gateway._tcp trên mạng nội bộ để các công cụ tự tìm thấy proxy.',
        type: 'bool',
        def: false,
      },
      {
        path: 'server.kv-store.disabled',
        label: 'Tắt lưu trữ bbolt KV cục bộ',
        help: 'Mặc định proxy lưu trạng thái phiên vào kv.db; bật mục này để chỉ giữ trên RAM.',
        type: 'bool',
        def: false,
      },
      {
        path: 'server.kv-store.path',
        label: 'Đường dẫn file bbolt KV tuỳ chỉnh',
        help: 'Để trống sẽ lưu mặc định tại <auth-dir>/kv.db.',
        type: 'text',
        placeholder: '~/.onehub-proxy/kv.db',
      },
      {
        path: 'server.tls.enable',
        label: 'Bật HTTPS trực tiếp (TLS)',
        help: 'Chỉ bật khi đã khai báo đường dẫn chứng chỉ cert và khoá riêng key bên dưới (cần khởi động lại).',
        type: 'bool',
        def: false,
        danger: true,
      },
      {
        path: 'server.tls.cert',
        label: 'Đường dẫn chứng chỉ TLS (.crt / .pem)',
        help: 'File chứng chỉ HTTPS khi bật server.tls.enable.',
        type: 'text',
        placeholder: '/etc/ssl/certs/onehub.pem',
      },
      {
        path: 'server.tls.key',
        label: 'Đường dẫn khoá riêng TLS (.key)',
        help: 'File private key tương ứng với chứng chỉ TLS.',
        type: 'text',
        placeholder: '/etc/ssl/private/onehub.key',
      },
      {
        path: 'server.github-token',
        label: 'GitHub Token toàn cục',
        help: 'Dùng khi tải catalog/release từ GitHub để tránh giới hạn rate-limit (ưu tiên hơn biến GITHUB_TOKEN).',
        type: 'text',
        placeholder: 'ghp_...',
        secret: true,
      },
    ],
  },
  {
    id: 'management',
    category: 'server',
    title: 'Quản trị & Giao diện điều khiển (Management)',
    subtitle: 'Quyền truy cập bảng điều khiển từ xa, bật/tắt giao diện web /ui/ và địa chỉ TUI',
    fields: [
      {
        path: 'management.allow-remote',
        label: 'Cho phép quản lý từ máy khác (Allow Remote)',
        help: 'Cần bật khi chạy trên VPS và truy cập /ui/ từ xa. Chỉ bật khi đã đặt mật khẩu mạnh.',
        type: 'bool',
        def: false,
        danger: true,
      },
      {
        path: 'management.disable-control-panel',
        label: 'Tắt giao diện điều khiển Web (/ui/)',
        help: 'Khi bật, đường dẫn /ui/ sẽ trả về 404 (Management API vẫn hoạt động cho CLI/TUI). Cẩn thận: bạn sẽ cần sửa config.yaml nếu muốn mở lại /ui/.',
        type: 'bool',
        def: false,
        danger: true,
      },
      {
        path: 'management.base-url',
        label: 'Base URL cho chế độ TUI từ xa',
        help: 'Địa chỉ mặc định khi chạy lệnh `./onehub-proxy --tui`. Để trống = http://127.0.0.1:<port>.',
        type: 'text',
        placeholder: 'http://127.0.0.1:8317',
      },
    ],
  },
  {
    id: 'requests',
    category: 'requests',
    title: 'Kết nối ra ngoài & Giữ luồng Streaming (Requests)',
    subtitle: 'Proxy mạng, thời gian bắt tay TLS và gửi nhịp tim giữ kết nối SSE/HTTP',
    fields: [
      {
        path: 'requests.proxy-url',
        label: 'Proxy mạng ra ngoài (Outbound Proxy)',
        help: 'Hỗ trợ http/https/socks5 khi gọi tới các nhà cung cấp AI. Để trống = kết nối trực tiếp.',
        type: 'text',
        placeholder: 'socks5://127.0.0.1:1080',
      },
      {
        path: 'requests.tls-handshake-timeout-seconds',
        label: 'Giới hạn thời gian bắt tay uTLS (giây)',
        help: 'Ngắt kết nối treo ở bước TLS ClientHello để chuyển nhanh sang tài khoản khác (0 = tắt).',
        type: 'number',
        def: 0,
      },
      {
        path: 'requests.passthrough-headers',
        label: 'Chuyển tiếp Header phản hồi từ Upstream',
        help: 'Trả kèm các header đã lọc từ nhà cung cấp về cho ứng dụng phía client.',
        type: 'bool',
        def: false,
      },
      {
        path: 'requests.nonstream-keepalive-interval',
        label: 'Chu kỳ giữ kết nối cho request không stream (giây)',
        help: 'Gửi dòng trống định kỳ để tránh bị Reverse Proxy (Nginx/Cloudflare) ngắt kết nối chờ lâu (0 = tắt).',
        type: 'number',
        def: 0,
      },
      {
        path: 'requests.streaming.keepalive-seconds',
        label: 'Chu kỳ gửi nhịp tim SSE Keep-Alive (giây)',
        help: 'Gửi heartbeat trên luồng SSE đang mở mỗi N giây (0 = tắt).',
        type: 'number',
        def: 0,
      },
      {
        path: 'requests.streaming.bootstrap-retries',
        label: 'Số lần thử lại an toàn trước byte đầu tiên',
        help: 'Tự động thử lại kết nối stream bị đứt trước khi token đầu tiên kịp gửi đi (0 = tắt).',
        type: 'number',
        def: 0,
      },
      {
        path: 'requests.streaming.send-keepalive-before-ft',
        label: 'Gửi SSE Keep-Alive trước token đầu tiên',
        help: 'Khi bật kèm keepalive-seconds > 0, gửi heartbeat ngay trong lúc model đang suy nghĩ.',
        type: 'bool',
        def: false,
      },
    ],
  },
  {
    id: 'client-compat',
    category: 'compat',
    title: 'Tương thích phía Client (Codex & Claude)',
    subtitle: 'Điều chỉnh khả năng công cụ và định dạng luồng hội thoại cho Codex CLI/Desktop và Claude Code',
    fields: [
      {
        path: 'client.codex.enable-apply-patch',
        label: 'Quảng bá công cụ apply_patch tự do cho Codex',
        help: 'Cho phép các model cầu nối không phải GPT cũng khai báo hỗ trợ freeform apply_patch.',
        type: 'bool',
        def: false,
      },
      {
        path: 'client.codex.optimize-multi-agent-v2',
        label: 'Tối ưu hoá Multi-Agent v2 cho Codex',
        help: 'Chuẩn hoá thông điệp spawn_agent / agent_message cho Codex Desktop, TUI và các giao thức chéo.',
        type: 'bool',
        def: false,
      },
      {
        path: 'client.codex.web-search-result-cache.enabled',
        label: 'Lưu đệm kết quả Web Search của Codex theo phiên',
        help: 'Giữ lại kết quả tìm kiếm khi Codex phát lại các lượt web_search_call đã lược bỏ nội dung.',
        type: 'bool',
        def: false,
      },
      {
        path: 'client.codex.web-search-result-cache.ttl',
        label: 'Thời hạn bộ đệm Web Search Codex',
        help: 'Thời gian lưu kết quả tìm kiếm trên mỗi phiên (mặc định: 24h).',
        type: 'text',
        placeholder: '24h',
      },
      {
        path: 'client.codex.web-search-result-cache.limit',
        label: 'Số mục tối đa trong bộ đệm Web Search',
        help: 'Giới hạn số truy vấn tìm kiếm được lưu giữ.',
        type: 'number',
        def: 1024,
      },
      {
        path: 'client.claude.show-codex-commentary',
        label: 'Hiển thị lời dẫn Codex thành văn bản Claude',
        help: 'Chuyển các đoạn commentary công khai của Codex thành text hiển thị thay vì ẩn trong thinking.',
        type: 'bool',
        def: false,
      },
    ],
  },
  {
    id: 'upstream-codex',
    category: 'compat',
    title: 'Hành vi gửi tới Upstream — OpenAI Codex',
    subtitle: 'Nén WebSocket/request, đệm đầu luồng chống quá tải và cách ly hạn mức theo từng model',
    fields: [
      {
        path: 'upstream.codex.websocket-compression',
        label: 'Nén WebSocket (permessage-deflate)',
        help: 'Bật nén trên kết nối WebSocket Codex hai chiều.',
        type: 'bool',
        def: true,
      },
      {
        path: 'upstream.codex.upstream-request-compression',
        label: 'Nén zstd cho Request gửi tới ChatGPT Codex',
        help: 'Nén body bằng zstd cho tài khoản OAuth Codex giống ứng dụng chính thức (tự gửi lại bản thường nếu bị từ chối).',
        type: 'bool',
        def: false,
      },
      {
        path: 'upstream.codex.upstream-request-compression-min-bytes',
        label: 'Ngưỡng nén Request Codex tối thiểu (bytes)',
        help: 'Body nhỏ hơn ngưỡng này sẽ không nén zstd.',
        type: 'number',
        def: 1024,
      },
      {
        path: 'upstream.codex.stream-bootstrap-buffering',
        label: 'Đệm sự kiện mở đầu Stream để tự chuyển tài khoản khi quá tải',
        help: 'Giữ lại các khung khởi tạo rỗng cho tới khi có token đầu tiên để kịp failover nếu gặp lỗi server_is_overloaded.',
        type: 'bool',
        def: false,
      },
      {
        path: 'upstream.codex.stream-bootstrap-timeout',
        label: 'Thời gian giữ đệm Stream tối đa',
        help: 'Ví dụ "20s" khi chạy sau Nginx/Cloudflare để tránh timeout đọc; "0" = không giới hạn thời gian.',
        type: 'text',
        placeholder: '0',
      },
      {
        path: 'upstream.codex.model-level-cooling',
        label: 'Tạm nghỉ theo từng Model cho Codex',
        help: 'Khi một model hết hạn mức, chỉ tạm nghỉ model đó thay vì khoá toàn bộ tài khoản Codex.',
        type: 'bool',
        def: false,
      },
      {
        path: 'upstream.codex.orphan-delegation-compatibility',
        label: 'Tương thích Output uỷ quyền mồ côi (collab_spawn)',
        help: 'Chuyển các function_call_output thiếu call_id từ subagent thành user message hợp lệ.',
        type: 'bool',
        def: false,
      },
      {
        path: 'upstream.codex.response-steering',
        label: 'Điều hướng song công WebSocket (Thử nghiệm)',
        help: 'Cho phép gửi điều hướng trực tiếp trên cùng kết nối Codex Responses WebSocket.',
        type: 'bool',
        def: false,
      },
      {
        path: 'upstream.codex.disable-codex-cloaking',
        label: 'Tắt giả lập Header Codex mặc định',
        help: 'Không tự gắn User-Agent và Originator chuẩn của Codex CLI lên request.',
        type: 'bool',
        def: false,
      },
    ],
  },
  {
    id: 'upstream-claude-xai',
    category: 'compat',
    title: 'Hành vi gửi tới Upstream — Anthropic Claude & xAI',
    subtitle: 'Cách ly hạn mức theo model, tìm kiếm công cụ gốc, dự phòng từ chối và tìm kiếm X',
    fields: [
      {
        path: 'upstream.claude.model-level-cooling',
        label: 'Tạm nghỉ theo từng Model cho Claude',
        help: 'Chỉ tạm nghỉ đúng model chạm hạn mức (ví dụ Opus) để vẫn dùng được Sonnet/Haiku trên cùng tài khoản.',
        type: 'bool',
        def: false,
      },
      {
        path: 'upstream.claude.tool-search',
        label: 'Hỗ trợ Anthropic Native Tool Search',
        help: 'Chuyển tool_search của Codex thành defer_loading + tool_reference giúp giữ nguyên tiền tố prompt cache.',
        type: 'bool',
        def: false,
      },
      {
        path: 'upstream.claude.server-side-fallback',
        label: 'Tự chèn model dự phòng phía server Anthropic',
        help: 'Cho phép Anthropic tự chuyển model dự phòng khi gặp từ chối trên các luồng đã cloaking.',
        type: 'bool',
        def: false,
      },
      {
        path: 'upstream.claude.session-date-pin-days',
        label: 'Số ngày ghim ngày hiện tại theo phiên (RAM mode)',
        help: 'Tránh đổi currentDate giữa chừng làm hỏng chữ ký thinking và prompt cache khi tắt KV store.',
        type: 'number',
        def: 7,
      },
      {
        path: 'upstream.claude.disable-claude-cloak-mode',
        label: 'Tắt chế độ Cloaking mặc định của Claude',
        help: 'Giữ nguyên system prompt gốc thay vì bọc định danh Claude Code CLI cho các client bên ngoài.',
        type: 'bool',
        def: false,
      },
      {
        path: 'upstream.claude.disable-cloaking-model-list',
        label: 'Giữ nguyên ID model gốc khi liệt kê Model Anthropic',
        help: 'Trả về mã model gốc thay vì ID đã cloaking trên endpoint danh sách model.',
        type: 'bool',
        def: false,
      },
      {
        path: 'upstream.xai.inject-x-search',
        label: 'Tự động gắn công cụ x_search cho Grok (xAI)',
        help: 'Chèn sẵn công cụ tìm kiếm X bản địa khi request gửi tới xAI chưa khai báo.',
        type: 'bool',
        def: false,
      },
    ],
  },
  {
    id: 'oauth-providers',
    category: 'oauth',
    title: 'Tài khoản OAuth & Nhà cung cấp thuê bao',
    subtitle: 'Thư mục lưu token, luồng làm mới tự động và tuỳ chọn riêng cho Antigravity, Claude, Codex, AI Studio',
    fields: [
      {
        path: 'oauth.auth-dir',
        label: 'Thư mục lưu trữ tài khoản OAuth',
        help: 'Nơi lưu các file JSON chứa token đăng nhập và cơ sở dữ liệu kv.db mặc định.',
        type: 'text',
        placeholder: '~/.onehub-proxy',
      },
      {
        path: 'oauth.auth-auto-refresh-workers',
        label: 'Số luồng tự động làm mới Token OAuth',
        help: 'Số worker xử lý làm mới token đồng thời (mặc định: 16).',
        type: 'number',
        def: 16,
        min: 1,
      },
      {
        path: 'oauth.providers.aistudio.ws-auth',
        label: 'Yêu cầu xác thực trên WebSocket AI Studio (/v1/ws)',
        help: 'Bảo vệ cổng WebSocket bằng khoá truy cập của proxy.',
        type: 'bool',
        def: true,
      },
      {
        path: 'oauth.providers.claude.oauth-include-create-api-key',
        label: 'Yêu cầu quyền org:create_api_key khi đăng nhập Claude',
        help: 'Giữ bật theo mặc định để tương thích đầy đủ với quy trình OAuth của claude.ai.',
        type: 'bool',
        def: true,
      },
      {
        path: 'oauth.providers.antigravity.antigravity-credits',
        label: 'Dùng Google One AI Credits khi hết hạn mức miễn phí',
        help: 'Cho phép Antigravity dùng tiếp số dư credit dự phòng sau khi hết lượt miễn phí.',
        type: 'bool',
        def: true,
      },
      {
        path: 'oauth.providers.antigravity.prompt-rejection-retry',
        label: 'Thử lại khi Antigravity từ chối System Prompt',
        help: 'Thử gửi lại 1 lần bằng cách gộp system prompt vào lượt user đầu tiên (mặc định tắt để bảo vệ tài khoản).',
        type: 'bool',
        def: false,
        danger: true,
      },
      {
        path: 'oauth.providers.antigravity.signature-cache-enabled',
        label: 'Kiểm tra bộ đệm chữ ký Thinking (Antigravity)',
        help: 'Ưu tiên và xác thực chữ ký khối suy nghĩ đã lưu cache để tránh lỗi 400 từ Google.',
        type: 'bool',
        def: true,
      },
      {
        path: 'oauth.providers.antigravity.tos-pause-window',
        label: 'Thời gian tạm dừng toàn nhóm khi gặp cảnh báo TOS',
        help: 'Đặt "0" để tắt, hoặc ví dụ "6h" để tự động bảo vệ toàn bộ tài khoản Antigravity khi có lỗi 403 TOS_VIOLATION.',
        type: 'text',
        placeholder: '0',
      },
      {
        path: 'oauth.providers.codex.signin-with-chatgpt-identifier',
        label: 'Định danh Sign in with ChatGPT (SIWC)',
        help: 'Tên ứng dụng gợi ý và tiền tố User-Agent cho luồng đăng nhập ChatGPT.',
        type: 'text',
        placeholder: 'CLIProxyAPI',
      },
      {
        path: 'oauth.providers.codex.live-media-relay.enabled',
        label: 'Chuyển tiếp âm thanh Codex Live WebRTC (Media Relay)',
        help: 'Chỉ bật khi cần proxy trực tiếp luồng UDP/WebRTC cho Codex Live (yêu cầu mở cổng UDP).',
        type: 'bool',
        def: false,
      },
    ],
  },
  {
    id: 'multimedia',
    category: 'oauth',
    title: 'Đa phương tiện — Tạo ảnh & Video (Multimedia)',
    subtitle: 'Kiểm soát endpoint tạo ảnh /v1/images/*, model nền GPT Image và thời hạn gắn phiên Video',
    fields: [
      {
        path: 'multimedia.disable-image-generation',
        label: 'Chế độ xử lý công cụ tạo ảnh (Image Generation)',
        help: 'Kiểm soát việc chèn công cụ image_generation và các route /v1/images/*.',
        type: 'select',
        def: false,
        options: [
          { v: false, l: 'Bật đầy đủ (false — mặc định)' },
          { v: 'chat', l: 'Chỉ bật /v1/images/*, không tự chèn vào chat ("chat")' },
          { v: 'passthrough', l: 'Giữ nguyên payload gốc từ client ("passthrough")' },
          { v: true, l: 'Tắt hoàn toàn mọi tính năng tạo ảnh (true)' },
        ],
      },
      {
        path: 'multimedia.gpt-image-2-base-model',
        label: 'Model nền cho luồng tạo ảnh Codex (gpt-*)',
        help: 'Model cơ sở dùng khi chạy công cụ image_generation qua Responses (bắt đầu bằng gpt-).',
        type: 'text',
        placeholder: 'gpt-5.4-mini',
      },
      {
        path: 'multimedia.video-result-auth-cache-ttl',
        label: 'Thời gian giữ liên kết tài khoản tạo Video',
        help: 'Thời gian gắn ID video (Grok / OpenAI) với đúng tài khoản đã khởi tạo để tải kết quả.',
        type: 'text',
        placeholder: '3h',
      },
    ],
  },
  {
    id: 'observability',
    category: 'system',
    title: 'Nhật ký, Thống kê & Chẩn đoán (Observability)',
    subtitle: 'Quay vòng dung lượng file log, lưu chi tiết request, bộ đếm RAM và cổng pprof',
    fields: [
      {
        path: 'observability.logs.logging-to-file',
        label: 'Ghi nhật ký ra file',
        help: 'Cần bật để đọc nhật ký trực tiếp tại trang Nhật ký.',
        type: 'bool',
        def: false,
      },
      {
        path: 'observability.logs.logs-max-total-size-mb',
        label: 'Giới hạn tổng dung lượng thư mục Log (MB)',
        help: 'Tự động xoá file log cũ nhất khi vượt giới hạn (khuyên đặt 100 MB; 0 = không giới hạn).',
        type: 'number',
        def: 0,
      },
      {
        path: 'observability.logs.error-logs-max-files',
        label: 'Số file log lỗi giữ lại tối đa',
        help: 'Số lượng file báo lỗi giữ lại khi tắt ghi toàn bộ request (0 = không tự dọn).',
        type: 'number',
        def: 10,
      },
      {
        path: 'observability.logs.debug',
        label: 'Chế độ gỡ lỗi chi tiết (Debug)',
        help: 'Ghi log rất chi tiết; nên tắt khi chạy ổn định để tiết kiệm đĩa.',
        type: 'bool',
        def: false,
      },
      {
        path: 'observability.logs.request-log',
        label: 'Lưu toàn bộ nội dung Request / Response',
        help: 'Ghi đầy đủ dữ liệu gửi đi và trả về vào đĩa. Tốn dung lượng và có thể chứa thông tin nhạy cảm.',
        type: 'bool',
        def: false,
        danger: true,
      },
      {
        path: 'observability.usage.usage-statistics-enabled',
        label: 'Tổng hợp thống kê lưu lượng trên bộ nhớ',
        help: 'Bật bộ đếm thống kê lưu lượng nội bộ cho Management API.',
        type: 'bool',
        def: false,
      },
      {
        path: 'observability.usage.redis-usage-queue-retention-seconds',
        label: 'Thời gian giữ hàng đợi sự kiện lưu lượng (giây)',
        help: 'Tối đa 3600 giây (mặc định: 60).',
        type: 'number',
        def: 60,
        min: 1,
      },
      {
        path: 'observability.pprof.enable',
        label: 'Bật máy chủ chẩn đoán hiệu năng Go (pprof)',
        help: 'Chỉ dùng khi cần phân tích CPU/RAM; luôn giữ địa chỉ lắng nghe ở 127.0.0.1.',
        type: 'bool',
        def: false,
        danger: true,
      },
      {
        path: 'observability.pprof.addr',
        label: 'Địa chỉ lắng nghe pprof',
        help: 'Mặc định: 127.0.0.1:8316.',
        type: 'text',
        placeholder: '127.0.0.1:8316',
      },
    ],
  },
  {
    id: 'catalog-plugins',
    category: 'system',
    title: 'Danh mục Model tuỳ chỉnh & Plugin (Models & Plugins)',
    subtitle: 'Nguồn cập nhật danh mục model bên ngoài và cơ chế nạp thư viện động mở rộng',
    fields: [
      {
        path: 'models.catalog',
        label: 'Nguồn danh mục Model chung (URL hoặc đường dẫn tuyệt đối)',
        help: 'Để trống để dùng danh mục chính thức mặc định (tự làm mới mỗi 3 giờ).',
        type: 'text',
        placeholder: 'https://example.com/models.json',
      },
      {
        path: 'models.codex-catalog',
        label: 'Nguồn danh mục Model Codex tuỳ chỉnh',
        help: 'URL http(s) hoặc đường dẫn file tuyệt đối thay thế catalog Codex mặc định.',
        type: 'text',
        placeholder: '',
      },
      {
        path: 'models.devin-catalog',
        label: 'Nguồn danh mục Model Devin tuỳ chỉnh',
        help: 'URL http(s) hoặc đường dẫn file tuyệt đối thay thế catalog Devin mặc định.',
        type: 'text',
        placeholder: '',
      },
      {
        path: 'plugins.enabled',
        label: 'Cho phép nạp Plugin thư viện động',
        help: 'Plugin chạy chung tiến trình với proxy; chỉ bật khi bạn tin tưởng hoàn toàn nguồn plugin.',
        type: 'bool',
        def: false,
        danger: true,
      },
      {
        path: 'plugins.dir',
        label: 'Thư mục chứa Plugin',
        help: 'Đường dẫn thư mục nạp các file thư viện động (.so / .dylib / .dll).',
        type: 'text',
        placeholder: 'plugins',
      },
    ],
  },
]

type JsonRuleTarget = {
  path: string
  dotPath: string
  title: string
  desc: string
  fallback: unknown
  example: string
}

const JSON_RULE_TARGETS: JsonRuleTarget[] = [
  {
    path: 'requests/payload',
    dotPath: 'requests.payload',
    title: 'Quy tắc biến đổi Payload (requests.payload)',
    desc: 'Tự động gán mặc định (default), ghi đè (override), thay thế chuỗi/regex (replace) hoặc xoá tham số (filter) theo từng model và giao thức trước khi gửi đi.',
    fallback: { default: [], 'default-raw': [], override: [], 'override-raw': [], replace: [], filter: [] },
    example: `{
  "default": [
    {
      "models": [{ "name": "gemini-2.5-pro", "protocol": "gemini" }],
      "params": { "generationConfig.thinkingConfig.thinkingBudget": 32768 }
    }
  ],
  "override": [],
  "replace": [],
  "filter": []
}`,
  },
  {
    path: 'oauth/model-alias',
    dotPath: 'oauth.model-alias',
    title: 'Tên gọi tắt Model OAuth (oauth.model-alias)',
    desc: 'Đặt tên ngắn gọn hoặc tạo bản sao (fork) cho model của các tài khoản OAuth theo từng nhà cung cấp (claude, codex, antigravity, gemini, xai, kimi, meta, copilot).',
    fallback: {},
    example: `{
  "claude": [{ "name": "claude-sonnet-4-5-20250929", "alias": "sonnet" }],
  "codex": [{ "name": "gpt-5", "alias": "g5" }]
}`,
  },
  {
    path: 'oauth/excluded-models',
    dotPath: 'oauth.excluded-models',
    title: 'Loại trừ Model OAuth (oauth.excluded-models)',
    desc: 'Ẩn và chặn định tuyến một số model nhất định (hỗ trợ ký tự đại diện *) trên các tài khoản OAuth.',
    fallback: {},
    example: `{
  "codex": ["*-mini"],
  "claude": ["*haiku*"]
}`,
  },
  {
    path: 'oauth/settings',
    dotPath: 'oauth.settings',
    title: 'Ghi đè thông số Model OAuth (oauth.settings)',
    desc: 'Tuỳ chỉnh giới hạn ngữ cảnh (max-context-length) quảng bá về client cho từng model OAuth.',
    fallback: {},
    example: `{
  "codex": [{ "name": "gpt-5", "max-context-length": 400000 }]
}`,
  },
  {
    path: 'oauth/request-scoped-errors',
    dotPath: 'oauth.request-scoped-errors',
    title: 'Phân loại mã lỗi OAuth (oauth.request-scoped-errors)',
    desc: 'Định nghĩa cách xử lý (stop, stop-and-cooldown, continue, continue-and-cooldown) khi gặp mã lỗi cụ thể từ nhà cung cấp.',
    fallback: {},
    example: `{
  "claude": [{ "status": 400, "match": ["prompt is too long"], "action": "stop" }]
}`,
  },
  {
    path: 'server/trusted-proxies',
    dotPath: 'server.trusted-proxies',
    title: 'Reverse Proxy tin cậy (server.trusted-proxies)',
    desc: 'Danh sách địa chỉ IP hoặc dải mạng CIDR được phép truyền header X-Forwarded-For (cần khởi động lại sau khi đổi).',
    fallback: [],
    example: `["127.0.0.1", "10.0.0.0/8"]`,
  },
  {
    path: 'plugins/configs',
    dotPath: 'plugins.configs',
    title: 'Cấu hình chi tiết từng Plugin (plugins.configs)',
    desc: 'Bật/tắt, đặt thứ tự ưu tiên và truyền tham số riêng cho từng plugin động.',
    fallback: {},
    example: `{
  "my-plugin": { "enabled": true, "priority": 1 }
}`,
  },
]

type TabId = 'basic' | 'plugins' | 'rules' | 'yaml' | 'backup'

function initialTab(): TabId {
  const qs = window.location.hash.split('?')[1] ?? ''
  const tab = new URLSearchParams(qs).get('tab')
  if (tab === 'plugins' || tab === 'rules' || tab === 'yaml' || tab === 'backup') return tab
  return 'basic'
}

export default function Settings() {
  const toast = useToast()
  const { data, loading, error, reload } = useLoad(() => mgmt<Cfg>('/config'))
  const [tab, setTab] = useState<TabId>(initialTab)
  const [category, setCategory] = useState<CategoryId>('all')
  const [search, setSearch] = useState('')
  const [editingRule, setEditingRule] = useState<JsonRuleTarget | null>(null)

  useEffect(() => {
    const syncTabFromHash = () => {
      const qs = window.location.hash.split('?')[1] ?? ''
      const next = new URLSearchParams(qs).get('tab')
      if (next === 'basic' || next === 'plugins' || next === 'rules' || next === 'yaml' || next === 'backup') {
        setTab(next)
      }
    }
    window.addEventListener('hashchange', syncTabFromHash)
    return () => window.removeEventListener('hashchange', syncTabFromHash)
  }, [])

  const patch = async (path: string, value: unknown) => {
    try {
      await mgmt('/config', { method: 'PATCH', body: nest(path, value) })
      toast('Đã lưu — server tự áp dụng cấu hình mới')
      reload()
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  const filteredSections = useMemo(() => {
    const q = search.trim().toLowerCase()
    return SECTIONS.filter((s) => category === 'all' || s.category === category)
      .map((s) => ({
        ...s,
        fields: q
          ? s.fields.filter((f) => [f.label, f.help, f.path, s.title].some((t) => t.toLowerCase().includes(q)))
          : s.fields,
      }))
      .filter((s) => s.fields.length > 0)
  }, [category, search])

  const logToFile = !!get(data, 'observability.logs.logging-to-file')
  const logMaxMB = Number(get(data, 'observability.logs.logs-max-total-size-mb') ?? 0)
  const debugOn = !!get(data, 'observability.logs.debug')
  const retryRounds = Number(get(data, 'routing.retry.request-retry') ?? 3)

  return (
    <>
      <PageHeader
        title="Cấu hình"
        desc="Quản lý toàn bộ tuỳ chọn máy chủ v8, quy tắc biến đổi payload/model, file config.yaml và sao lưu dữ liệu."
        controls={
          <Segmented
            value={tab}
            onChange={setTab}
            options={[
              { value: 'basic', label: 'Tuỳ chọn chung' },
              { value: 'plugins', label: 'Kho Plugin' },
              { value: 'rules', label: 'Quy tắc JSON' },
              { value: 'yaml', label: 'config.yaml' },
              { value: 'backup', label: 'Dữ liệu & Sao lưu' },
            ]}
          />
        }
      />

      {tab === 'yaml' ? (
        <YamlEditor onSaved={reload} />
      ) : tab === 'backup' ? (
        <BackupPanel onSystemRestored={reload} />
      ) : tab === 'plugins' ? (
        <PluginStorePanel onConfigChanged={reload} />
      ) : loading && !data ? (
        <Spinner />
      ) : error ? (
        <div className="alert err">{error}</div>
      ) : tab === 'rules' ? (
        <>
          <div className="grid two">
            {JSON_RULE_TARGETS.map((target) => {
              const current = get(data, target.dotPath)
              const count = Array.isArray(current)
                ? current.length
                : current && typeof current === 'object'
                  ? Object.values(current).reduce<number>(
                      (sum, v) => sum + (Array.isArray(v) ? v.length : v != null ? 1 : 0),
                      0,
                    )
                  : 0
              return (
                <Card
                  key={target.path}
                  title={target.title}
                  actions={
                    <>
                      <Badge tone={count > 0 ? 'green' : 'gray'}>{count > 0 ? `${count} mục` : 'Mặc định'}</Badge>
                      <button type="button" className="btn sm" onClick={() => setEditingRule(target)}>
                        <IconSliders size={13} />
                        <span>Chỉnh sửa JSON</span>
                      </button>
                    </>
                  }
                >
                  <p className="muted small" style={{ marginTop: 0, marginBottom: 10 }}>
                    {target.desc}
                  </p>
                  <div className="xs mono muted">Đường dẫn: {target.dotPath}</div>
                </Card>
              )
            })}
          </div>
          {editingRule && (
            <JsonPathModal
              target={editingRule}
              onClose={() => setEditingRule(null)}
              onSaved={() => {
                setEditingRule(null)
                reload()
              }}
            />
          )}
        </>
      ) : (
        <>
          {data && (
            <ConfigAdvisories
              logToFile={logToFile}
              logMaxMB={logMaxMB}
              debugOn={debugOn}
              retryRounds={retryRounds}
              onPatch={patch}
            />
          )}

          <div className="filter-bar">
            <Segmented value={category} onChange={setCategory} options={CATEGORIES} />
            <SearchField value={search} onChange={setSearch} placeholder="Tìm tuỳ chọn hoặc khoá YAML…" />
          </div>

          {filteredSections.length === 0 ? (
            <Card>
              <Empty>Không tìm thấy tuỳ chọn nào khớp với từ khoá “{search}”.</Empty>
            </Card>
          ) : (
            filteredSections.map((s) => (
              <div key={s.id}>
                <SectionTitle title={s.title} subtitle={s.subtitle} />
                <Card>
                  <div className="settings">
                    {s.fields.map((f) => (
                      <SettingRow key={f.path} field={f} value={get(data, f.path)} onSave={(v) => patch(f.path, v)} />
                    ))}
                  </div>
                </Card>
              </div>
            ))
          )}
        </>
      )}
    </>
  )
}

function ConfigAdvisories({
  logToFile,
  logMaxMB,
  debugOn,
  retryRounds,
  onPatch,
}: {
  logToFile: boolean
  logMaxMB: number
  debugOn: boolean
  retryRounds: number
  onPatch: (path: string, value: unknown) => void
}) {
  const warnings: { id: string; text: string; actionLabel: string; apply: () => void }[] = []

  if (logToFile && logMaxMB <= 0) {
    warnings.push({
      id: 'log-cap',
      text: 'Đang bật ghi log ra file nhưng chưa giới hạn dung lượng (logs-max-total-size-mb = 0). File log cũ sẽ không tự dọn.',
      actionLabel: 'Giới hạn 100 MB',
      apply: () => onPatch('observability.logs.logs-max-total-size-mb', 100),
    })
  }
  if (retryRounds === 0) {
    warnings.push({
      id: 'retry-zero',
      text: 'Số vòng thử lại bổ sung đang đặt bằng 0 (routing.retry.request-retry = 0). Khi gặp lỗi 429/5xx ở vòng đầu sẽ không thử vòng kế tiếp.',
      actionLabel: 'Đặt 3 vòng retry',
      apply: () => onPatch('routing.retry.request-retry', 3),
    })
  }
  if (debugOn) {
    warnings.push({
      id: 'debug-on',
      text: 'Chế độ debug đang bật — log sẽ ghi rất chi tiết. Nên tắt khi hệ thống đã vận hành ổn định.',
      actionLabel: 'Tắt debug',
      apply: () => onPatch('observability.logs.debug', false),
    })
  }

  if (warnings.length === 0) return null

  return (
    <div className="stack" style={{ marginBottom: 16 }}>
      {warnings.map((w) => (
        <div key={w.id} className="alert warn" style={{ justifyContent: 'space-between', marginBottom: 0, flexWrap: 'wrap' }}>
          <div className="row gap" style={{ flex: '1 1 320px' }}>
            <IconAlert size={16} />
            <span>{w.text}</span>
          </div>
          <button type="button" className="btn sm" onClick={w.apply}>
            {w.actionLabel}
          </button>
        </div>
      ))}
    </div>
  )
}

function JsonPathModal({
  target,
  onClose,
  onSaved,
}: {
  target: JsonRuleTarget
  onClose: () => void
  onSaved: () => void
}) {
  const toast = useToast()
  const [text, setText] = useState('')
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [err, setErr] = useState('')

  useEffect(() => {
    let alive = true
    setLoading(true)
    getConfigPath(target.path, target.fallback)
      .then((val) => {
        if (alive) setText(JSON.stringify(val ?? target.fallback, null, 2))
      })
      .catch((e) => {
        if (alive) setErr(errorText(e))
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [target])

  const submit = async () => {
    setErr('')
    let parsed: unknown
    try {
      parsed = JSON.parse(text)
    } catch (e) {
      setErr(`JSON không hợp lệ: ${errorText(e)}`)
      return
    }
    setSaving(true)
    try {
      await putConfigPath(target.path, parsed)
      toast(`Đã lưu ${target.dotPath}`)
      onSaved()
    } catch (e) {
      setErr(errorText(e))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Modal
      open
      title={target.title}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn sm ghost" onClick={() => setText(target.example)}>
            Điền mẫu ví dụ
          </button>
          <button type="button" className="btn" onClick={onClose}>
            Huỷ
          </button>
          <button type="button" className="btn primary" disabled={loading || saving} onClick={submit}>
            {saving ? 'Đang lưu…' : 'Lưu cấu hình'}
          </button>
        </>
      }
    >
      <div className="stack">
        <p className="muted small" style={{ margin: 0 }}>
          {target.desc}
        </p>
        {loading ? (
          <Spinner />
        ) : (
          <textarea
            className="input mono editor"
            rows={16}
            value={text}
            onChange={(e) => setText(e.target.value)}
            spellCheck={false}
          />
        )}
        {err && <div className="alert err" style={{ marginBottom: 0 }}>{err}</div>}
      </div>
    </Modal>
  )
}

function formatLabel(format: string): string {
  switch (format) {
    case 'zip':
      return 'Gói lưu trữ hệ thống (.ZIP)'
    case 'bundle_json':
      return 'Gói sao lưu hợp nhất (.JSON)'
    case 'config_yaml':
      return 'File cấu hình (config.yaml)'
    case 'oauth_json':
      return 'File tài khoản OAuth (.json)'
    case 'oauth_multi_json':
      return 'Nhiều file tài khoản OAuth (.json)'
    default:
      return format || 'Gói sao lưu'
  }
}

function BackupPanel({ onSystemRestored }: { onSystemRestored?: () => void }) {
  const toast = useToast()
  const { data: status, loading, reload } = useLoad(getBackupStatus)

  const [exportOpts, setExportOpts] = useState<Required<BackupExportOptions>>({
    include_oauth: true,
    include_config: true,
    include_keys: true,
    include_optimizer: true,
    include_telemetry: true,
  })
  const [showOAuthList, setShowOAuthList] = useState(false)

  const [selectedFiles, setSelectedFiles] = useState<File[]>([])
  const [preview, setPreview] = useState<ImportPreview | null>(null)
  const [previewBusy, setPreviewBusy] = useState(false)
  const [dragOver, setDragOver] = useState(false)

  const [importOpts, setImportOpts] = useState<BackupImportOptions>({
    mode: 'merge',
    import_oauth: true,
    replace_oauth: false,
    import_config: true,
    preserve_server_network: true,
    import_keys: true,
    import_optimizer: true,
    import_telemetry: true,
  })

  const [busy, setBusy] = useState(false)
  const [seedInfo, setSeedInfo] = useState<{ seed: string; size_bytes: number; copied: boolean } | null>(null)
  const [lastSummary, setLastSummary] = useState<ImportSummary | null>(null)
  const fileRef = useRef<HTMLInputElement>(null)

  const onCopyCloudSeed = async () => {
    setBusy(true)
    try {
      const res = await getCloudSeed()
      let copied = false
      try {
        await navigator.clipboard.writeText(res.seed)
        copied = true
      } catch {
        copied = false
      }
      setSeedInfo({ seed: res.seed, size_bytes: res.size_bytes, copied })
      toast(
        copied
          ? `Đã chép chuỗi ONEHUB_CLOUD_SEED (${fmtBytes(res.size_bytes)}) vào Clipboard!`
          : `Đã tạo chuỗi ONEHUB_CLOUD_SEED (${fmtBytes(res.size_bytes)}) — hãy bấm sao chép bên dưới`,
      )
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const onExportZip = async () => {
    setBusy(true)
    try {
      await exportBackupZip(exportOpts)
      toast('Đã tải xuống gói sao lưu hệ thống (.ZIP) gồm OAuth + config.yaml + SQLite')
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const onExportJSON = async () => {
    setBusy(true)
    try {
      await exportBackupJSON(exportOpts)
      toast('Đã tải xuống file sao lưu hợp nhất (.JSON)')
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const onExportYAML = async () => {
    setBusy(true)
    try {
      await exportBackupYAML()
      toast('Đã tải xuống file config.yaml')
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const onExportDB = async () => {
    setBusy(true)
    try {
      await exportBackupSQLite()
      toast('Đã tải xuống file SQLite (.db)')
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const handleFilesSelected = async (files: File[]) => {
    if (!files.length) return
    setSelectedFiles(files)
    setLastSummary(null)
    setPreviewBusy(true)
    try {
      const p = await previewBackupFiles(files)
      setPreview(p)
      setImportOpts((prev) => ({
        ...prev,
        import_oauth: p.oauth_count > 0,
        import_config: p.has_config_yaml && p.config_valid,
        import_keys: p.client_keys_count > 0 || p.meta_count > 0,
        import_optimizer: p.has_optimizer || p.health_records_count > 0,
        import_telemetry: p.flows_count > 0 || p.usage_count > 0 || p.alerts_count > 0,
      }))
    } catch (err) {
      setPreview(null)
      toast(`Không thể đọc file sao lưu: ${errorText(err)}`, 'err')
    } finally {
      setPreviewBusy(false)
    }
  }

  const onFilePicked = (e: ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(e.target.files ?? [])
    e.target.value = ''
    void handleFilesSelected(files)
  }

  const onDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    setDragOver(false)
    const files = Array.from(e.dataTransfer.files ?? [])
    void handleFilesSelected(files)
  }

  const onRunImport = async () => {
    if (!selectedFiles.length) return
    setBusy(true)
    try {
      const res = await importBackupFiles(selectedFiles, importOpts)
      setLastSummary(res.summary)
      toast(
        `Khôi phục hoàn tất: ${res.summary.oauth_imported} OAuth · ${res.summary.providers_imported} nguồn API · ${res.summary.api_keys_added} key mới`,
      )
      setSelectedFiles([])
      setPreview(null)
      reload()
      onSystemRestored?.()
    } catch (err) {
      toast(`Nhập thất bại: ${errorText(err)}`, 'err')
    } finally {
      setBusy(false)
    }
  }

  const providerEntries = Object.entries(status?.oauth_providers ?? {})

  return (
    <>
      <div className="grid stats">
        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Tài khoản OAuth (auth-dir)</span>
            <span className={`kpi-pill ${(status?.oauth_count ?? 0) > 0 ? 'green' : ''}`}>
              {status?.oauth_count ?? 0} file .json
            </span>
          </div>
          <div className="kpi-value" style={{ fontSize: 22 }}>
            {loading && !status ? '…' : `${status?.oauth_count ?? 0} tài khoản`}
          </div>
          {providerEntries.length > 0 && (
            <div className="chips" style={{ marginTop: 6 }}>
              {providerEntries.map(([prov, count]) => (
                <Badge key={prov} tone="gray">
                  {prov}: {count}
                </Badge>
              ))}
            </div>
          )}
        </Card>

        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Cấu hình & Nguồn API</span>
            <span className="kpi-pill accent">{status?.config_path || 'config.yaml'}</span>
          </div>
          <div className="kpi-value" style={{ fontSize: 22 }}>
            {loading && !status ? '…' : `${status?.upstream_providers_count ?? 0} nguồn`}
          </div>
          <div className="xs muted" style={{ marginTop: 6 }}>
            {status?.client_keys_count ?? 0} khoá truy cập client · {fmtBytes(status?.config_size_bytes ?? 0)}
          </div>
        </Card>

        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Combo & Health Guard</span>
            <span className={`kpi-pill ${status?.rtk_enabled ? 'green' : ''}`}>
              {status?.rtk_enabled ? 'RTK Bật' : 'RTK Tắt'}
            </span>
          </div>
          <div className="kpi-value" style={{ fontSize: 22 }}>
            {loading && !status ? '…' : `${status?.combos_count ?? 0} combo`}
          </div>
          <div className="xs muted" style={{ marginTop: 6 }}>
            {status?.healthy_models_count ?? 0}/{status?.health_records_count ?? 0} model sống đã lưu
          </div>
        </Card>

        <Card className="kpi-card">
          <div className="kpi-top">
            <span className="kpi-label">Cơ sở dữ liệu SQLite</span>
            <span className="kpi-pill green">WAL</span>
          </div>
          <div className="kpi-value" style={{ fontSize: 22 }}>
            {loading && !status ? '…' : fmtBytes(status?.db_size_bytes ?? 0)}
          </div>
          <div className="xs muted" style={{ marginTop: 6 }}>
            {status?.total_flows ?? 0} tuyến luồng · {status?.cache_entries ?? 0} bản ghi cache
          </div>
        </Card>
      </div>

      <div className="grid two">
        <Card
          title={
            <>
              <IconDownload size={15} />
              <span>Xuất & Sao lưu Toàn bộ Hệ thống</span>
            </>
          }
          subtitle="Đóng gói trọn bộ OAuth, config.yaml, Combo & SQLite để chuyển máy hoặc đẩy lên Render / VPS"
          actions={
            <button type="button" className="btn sm ghost" onClick={reload} title="Làm mới thống kê">
              <IconRefresh size={13} />
            </button>
          }
        >
          <div className="stack">
            <p className="muted small" style={{ margin: 0 }}>
              Chọn các thành phần muốn đưa vào gói sao lưu. Định dạng <b>.ZIP</b> lưu nguyên bản thư mục{' '}
              <code>auths/*.json</code>, file <code>config.yaml</code>, <code>onehub-data.db</code> và{' '}
              <code>bundle.json</code>.
            </p>

            <div className="stack" style={{ gap: 8 }}>
              <label className="check">
                <input
                  type="checkbox"
                  checked={exportOpts.include_oauth}
                  onChange={(e) => setExportOpts((s) => ({ ...s, include_oauth: e.target.checked }))}
                />
                <span>
                  <b>Tài khoản OAuth</b> (<code>auths/*.json</code> — Claude, Codex, Antigravity, Kiro AWS…){' '}
                  <Badge tone="accent">{status?.oauth_count ?? 0} file</Badge>
                </span>
              </label>

              <label className="check">
                <input
                  type="checkbox"
                  checked={exportOpts.include_config}
                  onChange={(e) => setExportOpts((s) => ({ ...s, include_config: e.target.checked }))}
                />
                <span>
                  <b>Cấu hình <code>config.yaml</code></b> (API key nguồn, NVIDIA NIM, Groq, OpenRouter, Routing, Plugin)
                </span>
              </label>

              <label className="check">
                <input
                  type="checkbox"
                  checked={exportOpts.include_keys}
                  onChange={(e) => setExportOpts((s) => ({ ...s, include_keys: e.target.checked }))}
                />
                <span>
                  <b>Khoá truy cập Client</b> (<code>sk-onehub-*</code>), ghi chú, nhóm & hạn mức sử dụng
                </span>
              </label>

              <label className="check">
                <input
                  type="checkbox"
                  checked={exportOpts.include_optimizer}
                  onChange={(e) => setExportOpts((s) => ({ ...s, include_optimizer: e.target.checked }))}
                />
                <span>
                  <b>Tối ưu RTK, Phân tầng Claude, Multi-Provider Combo & Health Guard</b>
                </span>
              </label>

              <label className="check">
                <input
                  type="checkbox"
                  checked={exportOpts.include_telemetry}
                  onChange={(e) => setExportOpts((s) => ({ ...s, include_telemetry: e.target.checked }))}
                />
                <span>
                  <b>Lịch sử lưu lượng, biểu đồ ngày & tuyến luồng Particle Flow</b>
                </span>
              </label>
            </div>

            {(status?.oauth_files?.length ?? 0) > 0 && (
              <div>
                <button
                  type="button"
                  className="btn sm ghost"
                  onClick={() => setShowOAuthList((v) => !v)}
                  style={{ paddingLeft: 0 }}
                >
                  {showOAuthList
                    ? 'Ẩn danh sách file OAuth'
                    : `Xem ${status?.oauth_files.length} file OAuth sẽ được sao lưu ▾`}
                </button>
                {showOAuthList && (
                  <div
                    className="stack"
                    style={{
                      marginTop: 6,
                      padding: 10,
                      borderRadius: 8,
                      background: 'var(--panel-2)',
                      maxHeight: 160,
                      overflowY: 'auto',
                      gap: 6,
                    }}
                  >
                    {status?.oauth_files.map((f) => (
                      <div key={f.name} className="row between wrap gap-sm xs">
                        <div className="row gap-sm">
                          <Badge tone={f.disabled ? 'gray' : 'green'}>{f.provider}</Badge>
                          <span className="mono">{f.label || f.name}</span>
                        </div>
                        <span className="muted">{fmtBytes(f.size_bytes)}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            <div className="row gap wrap">
              <button type="button" className="btn primary" disabled={busy} onClick={onExportZip}>
                <IconDownload size={14} />
                <span>Tải gói .ZIP đầy đủ (Khuyên dùng)</span>
              </button>
              <button type="button" className="btn" disabled={busy} onClick={onExportJSON}>
                <IconDownload size={14} />
                <span>Xuất 1 file .JSON hợp nhất</span>
              </button>
            </div>

            <div className="row gap wrap">
              <button type="button" className="btn sm" disabled={busy} onClick={onExportYAML}>
                <span>Chỉ tải config.yaml</span>
              </button>
              <button type="button" className="btn sm" disabled={busy} onClick={onExportDB}>
                <IconDatabase size={13} />
                <span>Chỉ tải SQLite (.db)</span>
              </button>
              <button type="button" className="btn sm" disabled={busy} onClick={onCopyCloudSeed}>
                <span>Tạo chuỗi ONEHUB_CLOUD_SEED (Render Free)</span>
              </button>
            </div>

            {seedInfo && (
              <div className="alert info small" style={{ flexDirection: 'column', alignItems: 'stretch', gap: 6, marginBottom: 0 }}>
                <div>
                  <b>Chống mất dữ liệu trên Render Free ({fmtBytes(seedInfo.size_bytes)}):</b> Vào{' '}
                  <b>Render → Environment</b>, tạo biến <code>ONEHUB_CLOUD_SEED</code> và dán chuỗi bên dưới. Mỗi khi Render ngủ 15 phút rồi thức dậy hoặc deploy mới, toàn bộ OAuth + API key + Combo sẽ tự nạp lại tức thì!
                </div>
                <textarea
                  className="input mono xs"
                  rows={3}
                  readOnly
                  value={seedInfo.seed}
                  onFocus={(e) => e.currentTarget.select()}
                />
              </div>
            )}
          </div>
        </Card>

        <Card
          title={
            <>
              <IconUpload size={15} />
              <span>Nhập & Di chuyển Dữ liệu Hệ thống</span>
            </>
          }
          subtitle="Hỗ trợ gói .ZIP, .JSON, file config.yaml hoặc kéo thả nhiều file OAuth .json"
        >
          <div className="stack">
            <div
              className="backup-drop"
              onDragOver={(e) => {
                e.preventDefault()
                setDragOver(true)
              }}
              onDragLeave={() => setDragOver(false)}
              onDrop={onDrop}
              style={
                dragOver
                  ? { borderColor: 'var(--accent)', background: 'var(--panel-2)' }
                  : undefined
              }
            >
              <span className="muted xs">
                Kéo thả file <b>.zip</b>, <b>.json</b>, <b>config.yaml</b> (hoặc nhiều file OAuth <b>.json</b>) vào đây
              </span>
              <div className="row gap wrap">
                <button type="button" className="btn" disabled={busy || previewBusy} onClick={() => fileRef.current?.click()}>
                  <IconUpload size={14} />
                  <span>{previewBusy ? 'Đang phân tích file…' : 'Chọn file sao lưu để kiểm tra & nhập'}</span>
                </button>
                {selectedFiles.length > 0 && (
                  <button
                    type="button"
                    className="btn sm ghost"
                    disabled={busy}
                    onClick={() => {
                      setSelectedFiles([])
                      setPreview(null)
                    }}
                  >
                    Huỷ chọn
                  </button>
                )}
              </div>
              <input
                ref={fileRef}
                type="file"
                accept=".zip,.json,.yaml,.yml,application/zip,application/json,text/yaml"
                multiple
                hidden
                onChange={onFilePicked}
              />
            </div>

            {preview && (
              <div
                className="stack"
                style={{
                  padding: 12,
                  borderRadius: 10,
                  border: '1px solid var(--border)',
                  background: 'var(--panel-2)',
                  gap: 10,
                }}
              >
                <div className="row between wrap gap-sm">
                  <div>
                    <div className="small strong">{formatLabel(preview.format)}</div>
                    <div className="xs muted">
                      {selectedFiles.map((f) => f.name).join(', ')}
                      {preview.exported_at ? ` · Xuất lúc ${new Date(preview.exported_at).toLocaleString()}` : ''}
                    </div>
                  </div>
                  <Badge tone={preview.has_config_yaml && !preview.config_valid ? 'red' : 'green'}>
                    {preview.has_config_yaml && !preview.config_valid ? 'YAML lỗi cú pháp' : 'Sẵn sàng khôi phục'}
                  </Badge>
                </div>

                <div className="chips">
                  <Badge tone={preview.oauth_count > 0 ? 'accent' : 'gray'}>
                    {preview.oauth_count} tài khoản OAuth
                  </Badge>
                  <Badge tone={preview.has_config_yaml ? 'accent' : 'gray'}>
                    {preview.has_config_yaml
                      ? `config.yaml (${preview.upstream_providers_count} nguồn API)`
                      : 'Không kèm config.yaml'}
                  </Badge>
                  <Badge tone={preview.combos_count > 0 ? 'accent' : 'gray'}>
                    {preview.combos_count} Combo
                  </Badge>
                  <Badge tone={preview.client_keys_count > 0 ? 'accent' : 'gray'}>
                    {preview.client_keys_count} khoá truy cập
                  </Badge>
                  <Badge tone="gray">{preview.flows_count} tuyến luồng</Badge>
                </div>

                {preview.oauth_accounts.length > 0 && (
                  <div className="xs muted">
                    <b>Tài khoản OAuth phát hiện:</b>{' '}
                    {preview.oauth_accounts.map((a) => `${a.provider} (${a.label || a.name})`).join(' · ')}
                  </div>
                )}

                {preview.upstream_provider_names.length > 0 && (
                  <div className="xs muted">
                    <b>Nguồn API trong config.yaml:</b> {preview.upstream_provider_names.join(' · ')}
                  </div>
                )}

                {preview.config_error && (
                  <div className="alert err small" style={{ marginBottom: 0 }}>
                    Lỗi đọc config.yaml: {preview.config_error}
                  </div>
                )}

                <div className="row between wrap gap-sm" style={{ paddingTop: 4 }}>
                  <span className="small strong">Chế độ khôi phục</span>
                  <Segmented
                    size="sm"
                    value={importOpts.mode}
                    onChange={(m) => setImportOpts((s) => ({ ...s, mode: m }))}
                    options={[
                      { value: 'merge', label: 'Gộp thông minh (Merge)' },
                      { value: 'replace', label: 'Thay thế (Replace)' },
                    ]}
                  />
                </div>

                <div className="stack" style={{ gap: 7 }}>
                  {preview.oauth_count > 0 && (
                    <label className="check">
                      <input
                        type="checkbox"
                        checked={importOpts.import_oauth}
                        onChange={(e) => setImportOpts((s) => ({ ...s, import_oauth: e.target.checked }))}
                      />
                      <span>
                        Khôi phục <b>{preview.oauth_count} tài khoản OAuth</b> vào <code>auth-dir</code> và nạp nóng ngay
                      </span>
                    </label>
                  )}

                  {preview.oauth_count > 0 && importOpts.mode === 'replace' && importOpts.import_oauth && (
                    <label className="check" style={{ paddingLeft: 22 }}>
                      <input
                        type="checkbox"
                        checked={importOpts.replace_oauth}
                        onChange={(e) => setImportOpts((s) => ({ ...s, replace_oauth: e.target.checked }))}
                      />
                      <span className="xs">Xoá các file OAuth cũ trên máy đích không nằm trong gói sao lưu</span>
                    </label>
                  )}

                  {preview.has_config_yaml && preview.config_valid && (
                    <>
                      <label className="check">
                        <input
                          type="checkbox"
                          checked={importOpts.import_config}
                          onChange={(e) => setImportOpts((s) => ({ ...s, import_config: e.target.checked }))}
                        />
                        <span>
                          Khôi phục cấu hình <b>config.yaml</b> ({preview.upstream_providers_count} nguồn API, quy tắc định tuyến & plugin)
                        </span>
                      </label>

                      {importOpts.import_config && (
                        <label className="check" style={{ paddingLeft: 22 }}>
                          <input
                            type="checkbox"
                            checked={importOpts.preserve_server_network}
                            onChange={(e) =>
                              setImportOpts((s) => ({ ...s, preserve_server_network: e.target.checked }))
                            }
                          />
                          <span className="xs">
                            <b>An toàn Cloud/Render:</b> Giữ nguyên <code>host</code>, <code>port</code>,{' '}
                            <code>auth-dir</code> & <code>management.secret-key</code> của máy đích (tránh mất kết nối khi chuyển từ máy cá nhân lên Render/VPS)
                          </span>
                        </label>
                      )}
                    </>
                  )}

                  {(preview.client_keys_count > 0 || preview.meta_count > 0) && (
                    <label className="check">
                      <input
                        type="checkbox"
                        checked={importOpts.import_keys}
                        onChange={(e) => setImportOpts((s) => ({ ...s, import_keys: e.target.checked }))}
                      />
                      <span>Khôi phục Khoá truy cập Client (<code>sk-onehub-*</code>) & phân nhóm</span>
                    </label>
                  )}

                  {(preview.has_optimizer || preview.health_records_count > 0) && (
                    <label className="check">
                      <input
                        type="checkbox"
                        checked={importOpts.import_optimizer}
                        onChange={(e) => setImportOpts((s) => ({ ...s, import_optimizer: e.target.checked }))}
                      />
                      <span>Khôi phục Tối ưu RTK, Phân tầng Claude, Combo đa Provider & Health Guard</span>
                    </label>
                  )}

                  {(preview.flows_count > 0 || preview.usage_count > 0) && (
                    <label className="check">
                      <input
                        type="checkbox"
                        checked={importOpts.import_telemetry}
                        onChange={(e) => setImportOpts((s) => ({ ...s, import_telemetry: e.target.checked }))}
                      />
                      <span>Khôi phục lịch sử lưu lượng & biểu đồ SQLite ({preview.flows_count} luồng)</span>
                    </label>
                  )}
                </div>

                <button type="button" className="btn primary" disabled={busy} onClick={onRunImport}>
                  <IconCheck size={14} />
                  <span>{busy ? 'Đang khôi phục & nạp nóng…' : 'Áp dụng Khôi phục ngay'}</span>
                </button>
              </div>
            )}

            {lastSummary && (
              <div className="alert ok small" style={{ marginBottom: 0 }}>
                <div>
                  <b>Khôi phục thành công ({lastSummary.mode}):</b> {lastSummary.oauth_imported} tài khoản OAuth ·{' '}
                  {lastSummary.config_restored ? `config.yaml (${lastSummary.providers_imported} nguồn API) · ` : ''}
                  {lastSummary.api_keys_added} khoá truy cập mới · {lastSummary.health_imported} bản ghi Health ·{' '}
                  {lastSummary.flows_imported} luồng SQLite.
                  {lastSummary.oauth_failed && lastSummary.oauth_failed.length > 0 && (
                    <div className="xs" style={{ marginTop: 4 }}>
                      Lưu ý OAuth bị bỏ qua: {lastSummary.oauth_failed.join('; ')}
                    </div>
                  )}
                </div>
              </div>
            )}
          </div>
        </Card>
      </div>
    </>
  )
}

function SettingRow({ field, value, onSave }: { field: Field; value: any; onSave: (v: unknown) => void }) {
  const initial =
    value ??
    (field.type === 'number'
      ? field.def
      : field.type === 'select'
        ? field.def
        : field.type === 'bool'
          ? (field.def ?? false)
          : '')
  const [draft, setDraft] = useState<any>(initial)
  useEffect(() => setDraft(initial), [initial])
  const dirty = draft !== initial

  return (
    <div className="setting">
      <div>
        <div className="row gap-sm wrap" style={{ alignItems: 'baseline' }}>
          <span className="strong">{field.label}</span>
          <code className="xs muted mono">{field.path}</code>
        </div>
        <div className="muted small">{field.help}</div>
      </div>
      <div className="row gap">
        {field.type === 'bool' && (
          <label className={`switch ${field.danger ? 'danger' : ''}`}>
            <input type="checkbox" checked={!!initial} onChange={(e) => onSave(e.target.checked)} />
            <span />
          </label>
        )}
        {field.type === 'select' && (
          <select
            className="input"
            value={JSON.stringify(initial)}
            onChange={(e) => onSave(JSON.parse(e.target.value))}
          >
            {field.options.map((o) => {
              const encoded = JSON.stringify(o.v)
              return (
                <option key={encoded} value={encoded}>
                  {o.l}
                </option>
              )
            })}
          </select>
        )}
        {(field.type === 'number' || field.type === 'text') && (
          <>
            <input
              className={`input ${field.type === 'number' ? 'num-input' : 'mono'}`}
              type={field.type === 'number' ? 'number' : field.secret ? 'password' : 'text'}
              min={field.type === 'number' ? (field.min ?? 0) : undefined}
              value={draft}
              placeholder={field.type === 'text' ? field.placeholder : undefined}
              onChange={(e) => setDraft(field.type === 'number' ? Number(e.target.value) : e.target.value)}
            />
            {dirty && (
              <button type="button" className="btn sm primary" onClick={() => onSave(draft)}>
                Lưu
              </button>
            )}
          </>
        )}
      </div>
    </div>
  )
}

function YamlEditor({ onSaved }: { onSaved: () => void }) {
  const toast = useToast()
  const [text, setText] = useState('')
  const [etag, setEtag] = useState('')
  const [original, setOriginal] = useState('')
  const [loading, setLoading] = useState(true)

  const load = async () => {
    setLoading(true)
    try {
      const res = await fetch('/v8/management/config.yaml', { headers: { Authorization: `Bearer ${getKey()}` } })
      if (!res.ok) throw new Error(`${res.status} ${res.statusText}`)
      const body = await res.text()
      setText(body)
      setOriginal(body)
      setEtag(res.headers.get('ETag') ?? '')
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setLoading(false)
    }
  }
  useEffect(() => {
    load()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const save = async () => {
    try {
      await mgmt('/config.yaml', { method: 'PUT', rawBody: text, contentType: 'application/yaml', headers: etag ? { 'If-Match': etag } : {} })
      toast('Đã lưu config.yaml')
      await load()
      onSaved()
    } catch (e) {
      if (e instanceof ApiError && (e.status === 412 || e.status === 409)) toast('File đã bị thay đổi ở nơi khác. Hãy tải lại rồi sửa tiếp.', 'err')
      else toast(errorText(e), 'err')
    }
  }

  if (loading) return <Spinner />
  return (
    <Card
      title="config.yaml"
      subtitle="Xem chú thích từng mục trong config.example.yaml"
      actions={
        <>
          <button type="button" className="btn sm" onClick={load}>
            <IconRefresh size={13} />
            <span>Tải lại</span>
          </button>
          <button type="button" className="btn sm primary" disabled={text === original} onClick={save}>
            Lưu thay đổi
          </button>
        </>
      }
    >
      <textarea className="input mono editor" rows={28} value={text} onChange={(e) => setText(e.target.value)} spellCheck={false} />
    </Card>
  )
}

function PluginStorePanel({ onConfigChanged }: { onConfigChanged: () => void }) {
  const toast = useToast()
  const localLoad = useLoad(listPlugins)
  const [refreshStore, setRefreshStore] = useState(false)
  const storeLoad = useLoad(() => listPluginStore(refreshStore), [refreshStore])
  const [search, setSearch] = useState('')
  const [busyId, setBusyId] = useState<string | null>(null)

  const reloadAll = () => {
    localLoad.reload()
    storeLoad.reload()
    onConfigChanged()
  }

  const globalEnabled = !!localLoad.data?.plugins_enabled
  const installed = localLoad.data?.plugins ?? []
  const catalog = useMemo(() => {
    const q = search.trim().toLowerCase()
    const items = storeLoad.data?.plugins ?? []
    if (!q) return items
    return items.filter((p) =>
      [p.id, p.name, p.description, p.author, ...(p.tags ?? [])].some((s) => (s ?? '').toLowerCase().includes(q)),
    )
  }, [storeLoad.data, search])

  const toggleGlobal = async (next: boolean) => {
    try {
      await setPluginsGlobalEnabled(next)
      toast(next ? 'Đã bật hệ thống Plugin' : 'Đã tắt hệ thống Plugin')
      reloadAll()
    } catch (e) {
      toast(errorText(e), 'err')
    }
  }

  const togglePlugin = async (id: string, next: boolean) => {
    setBusyId(id)
    try {
      await setPluginItemEnabled(id, next)
      toast(next ? `Đã bật ${id}` : `Đã tắt ${id}`)
      reloadAll()
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusyId(null)
    }
  }

  const installOrUpdate = async (id: string, sourceId?: string) => {
    setBusyId(id)
    try {
      if (!globalEnabled) {
        await setPluginsGlobalEnabled(true)
      }
      const res = await installStorePlugin(id, sourceId)
      toast(
        res.restart_required
          ? `Đã tải ${id} v${res.version} — khởi động lại server để áp dụng bản mới`
          : `Đã cài đặt và bật ${id} v${res.version}`,
      )
      setTimeout(reloadAll, 800)
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusyId(null)
    }
  }

  const removePlugin = async (id: string) => {
    setBusyId(id)
    try {
      await deletePlugin(id)
      toast(`Đã gỡ plugin ${id}`)
      reloadAll()
    } catch (e) {
      toast(errorText(e), 'err')
    } finally {
      setBusyId(null)
    }
  }

  return (
    <div className="stack">
      <Card
        title="Hệ thống Plugin động (C-ABI)"
        subtitle={`Thư mục: ${localLoad.data?.plugins_dir ?? 'plugins'}`}
        actions={
          <label className="row gap small">
            <span>{globalEnabled ? 'Đang bật' : 'Đang tắt'}</span>
            <label className="switch">
              <input type="checkbox" checked={globalEnabled} onChange={(e) => toggleGlobal(e.target.checked)} />
              <span />
            </label>
          </label>
        }
      >
        <p className="muted small" style={{ margin: 0 }}>
          Cài đặt trực tiếp các nhà cung cấp mở rộng (như <b>Kiro OAuth / AWS CodeWhisperer</b>, <b>Gemini CLI</b>, bộ lọc bảo mật, định tuyến nâng cao) từ kho chính thức của CLIProxyAPI.
        </p>
      </Card>

      {installed.length > 0 && (
        <>
          <SectionTitle title="Plugin đã cài đặt" subtitle={`${installed.length} plugin trên máy chủ`} />
          <div className="grid two">
            {installed.map((p) => (
              <Card
                key={p.id}
                title={
                  <>
                    <span>{p.metadata?.name || p.id}</span>
                    <Badge tone={p.effective_enabled ? 'green' : p.enabled ? 'amber' : 'gray'} dot>
                      {p.effective_enabled ? 'Đang chạy' : p.enabled ? 'Chờ bật hệ thống' : 'Đã tắt'}
                    </Badge>
                  </>
                }
                subtitle={p.metadata?.version ? `v${p.metadata.version} · ${p.id}` : p.id}
                actions={
                  <>
                    <label className="switch" title={p.enabled ? 'Tắt plugin' : 'Bật plugin'}>
                      <input
                        type="checkbox"
                        checked={p.enabled}
                        disabled={busyId === p.id}
                        onChange={(e) => togglePlugin(p.id, e.target.checked)}
                      />
                      <span />
                    </label>
                    <button
                      type="button"
                      className="btn sm ghost danger icon-only"
                      disabled={busyId === p.id}
                      title="Gỡ plugin"
                      onClick={() => removePlugin(p.id)}
                    >
                      <IconTrash size={14} />
                    </button>
                  </>
                }
              >
                <div className="row gap-sm wrap">
                  {p.supports_oauth && <Badge tone="blue">OAuth: {p.oauth_provider || p.id}</Badge>}
                  {p.supports_quota && <Badge tone="green">Hỗ trợ Hạn mức</Badge>}
                  {(p.menus ?? []).map((m) => (
                    <a
                      key={m.path}
                      className="btn sm"
                      href={resolveOAuthUrl(m.path)}
                      target="_blank"
                      rel="noreferrer"
                    >
                      <span>{m.menu || m.path}</span>
                      <IconArrowUpRight size={12} />
                    </a>
                  ))}
                </div>
              </Card>
            ))}
          </div>
        </>
      )}

      <SectionTitle
        title="Kho Plugin chính thức (CLIProxyAPI Store)"
        subtitle="Tự động tải đúng bản biên dịch cho hệ điều hành và kiến trúc CPU của máy chủ"
        action={
          <div className="row gap wrap">
            <SearchField value={search} onChange={setSearch} placeholder="Tìm Kiro, Gemini, Router…" compact />
            <button
              type="button"
              className="btn sm"
              onClick={() => {
                setRefreshStore(true)
                storeLoad.reload()
              }}
            >
              <IconRefresh size={13} />
              <span>Làm mới kho</span>
            </button>
          </div>
        }
      />

      {storeLoad.loading && !storeLoad.data ? (
        <Spinner />
      ) : storeLoad.error ? (
        <div className="alert err">{storeLoad.error}</div>
      ) : catalog.length === 0 ? (
        <Card>
          <Empty>Không tìm thấy plugin nào phù hợp.</Empty>
        </Card>
      ) : (
        <div className="grid two">
          {catalog.map((item) => {
            const busy = busyId === item.id
            return (
              <Card
                key={item.store_id}
                title={
                  <>
                    <span>{item.name}</span>
                    {item.effective_enabled ? (
                      <Badge tone="green" dot>
                        Đang chạy
                      </Badge>
                    ) : item.installed ? (
                      <Badge tone="blue">Đã tải</Badge>
                    ) : null}
                  </>
                }
                subtitle={`${item.id}${item.version ? ` · v${item.version}` : ''} · ${item.author}`}
                actions={
                  <button
                    type="button"
                    className={`btn sm ${item.installed && !item.update_available ? '' : 'primary'}`}
                    disabled={busy || (item.installed && !item.update_available && item.effective_enabled)}
                    onClick={() =>
                      item.installed && !item.update_available
                        ? togglePlugin(item.id, true)
                        : installOrUpdate(item.id, item.source_id)
                    }
                  >
                    {busy
                      ? 'Đang xử lý…'
                      : item.update_available
                        ? 'Cập nhật'
                        : item.effective_enabled
                          ? 'Đã cài'
                          : item.installed
                            ? 'Kích hoạt'
                            : 'Cài đặt'}
                  </button>
                }
              >
                <p className="muted small" style={{ marginTop: 0, marginBottom: 10 }}>
                  {item.description}
                </p>
                <div className="row between wrap gap">
                  <div className="chips">
                    {(item.tags ?? []).slice(0, 4).map((t) => (
                      <span key={t} className="chip">
                        {t}
                      </span>
                    ))}
                  </div>
                  {item.repository && (
                    <a className="xs muted" href={item.repository} target="_blank" rel="noreferrer">
                      Mã nguồn ↗
                    </a>
                  )}
                </div>
              </Card>
            )
          })}
        </div>
      )}
    </div>
  )
}
