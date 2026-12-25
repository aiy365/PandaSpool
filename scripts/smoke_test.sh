#!/usr/bin/env bash
# PandaSpool 本地冒烟测试：起一个临时实例，验证鉴权、配置脱敏与核心 API（绝不使用生产账号凭据）。
set -euo pipefail
unset http_proxy https_proxy HTTP_PROXY HTTPS_PROXY
export no_proxy='*'

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PORT="${PORT:-18088}"
BASE="http://127.0.0.1:${PORT}"
TMP_DIR="$(mktemp -d)"
DATA="${TMP_DIR}/data"
COOKIE="${TMP_DIR}/cookie.txt"
BIN="${BIN:-}"
BUILT_TMP_BIN=0

cleanup() {
  if [[ -n "${SRV:-}" ]]; then
    kill "${SRV}" 2>/dev/null || true
    wait "${SRV}" 2>/dev/null || true
  fi
  if [[ "${BUILT_TMP_BIN}" == "1" && -n "${BIN}" ]]; then
    rm -f "${BIN}" 2>/dev/null || true
  fi
  rm -rf "${TMP_DIR}" 2>/dev/null || true
}
trap cleanup EXIT

if [[ -z "${BIN}" ]]; then
  GO_BIN="${GO_BIN:-/usr/local/go/bin/go}"
  if ! [[ -x "${GO_BIN}" ]]; then
    GO_BIN="$(command -v go)"
  fi
  BIN="${TMP_DIR}/pandaspool-smoke"
  BUILT_TMP_BIN=1
  (cd "${ROOT_DIR}" && GOTOOLCHAIN=auto "${GO_BIN}" build -o "${BIN}" ./cmd/pandaspool)
fi

mkdir -p "${DATA}"
PRINTPILOT_DATA_DIR="${DATA}" PRINTPILOT_LISTEN="127.0.0.1:${PORT}" "${BIN}" >"${TMP_DIR}/server.log" 2>&1 &
SRV=$!

for _ in {1..30}; do
  if curl -sf "${BASE}/api/health" >/dev/null 2>&1; then
    break
  fi
  sleep 0.2
done

say() { echo "== $1"; }

say "health:      $(curl -sf "${BASE}/api/health")"
say "static:      $(curl -s -o /dev/null -w '%{http_code}' "${BASE}/")"
say "bootstrap0:  $(curl -sf "${BASE}/api/bootstrap")"
say "me(no auth): $(curl -s -o /dev/null -w '%{http_code}' "${BASE}/api/me")"
say "summary401:  $(curl -s -o /dev/null -w '%{http_code}' "${BASE}/api/summary")"

say "setup(quote):$(curl -sf -X POST "${BASE}/api/setup" -H 'Content-Type: application/json' -d '{"title":"Panda \"Hub\"","username":"admin","password":"test-password-123"}')"
curl -sf "${BASE}/api/bootstrap" | python3 -c 'import sys,json; d=json.load(sys.stdin); assert d["ready"] is True and d["needs_setup"] is False and d["site"]["title"]=="Panda \"Hub\"", d'

say "login(bad):  $(curl -s -o /dev/null -w '%{http_code}' -X POST "${BASE}/api/login" -d '{"username":"admin","password":"wrong"}')"
say "login(ok):   $(curl -sf -c "${COOKIE}" -X POST "${BASE}/api/login" -d '{"username":"admin","password":"test-password-123"}')"
say "me(auth):    $(curl -sf -b "${COOKIE}" "${BASE}/api/me")"

AIRTOKEN="air-smoke-token-123456"
DESKTOKEN="desk-smoke-token-654321"
AITOKEN="ai-smoke-token-abcdef"

say "settings put: $(curl -sf -b "${COOKIE}" -X PUT "${BASE}/api/settings" -H 'Content-Type: application/json' -d "{
  \"site\":{\"title\":\"Panda \\\"Hub\\\"\"},
  \"ezviz\":{\"enabled\":false,\"channel\":\"1\",\"app_secret\":\"ez-secret\"},
  \"weather\":{\"name\":\"测试城\",\"lat\":22.54,\"lon\":114.06,\"cold_threshold_c\":0},
  \"pomodoro\":{\"work_min\":25,\"break_min\":5,\"long_break_min\":15,\"long_every\":4,\"notify\":false},
  \"automations\":{\"box_always_on\":true,\"print_boost_minutes\":12,\"cold_boost_minutes\":18,\"notify_delay_minutes\":15,\"manual_override_minutes\":30,\"wecom_secret\":\"wc-sec\"},
  \"air\":{\"token\":\"${AIRTOKEN}\"},
  \"desk\":{\"token\":\"${DESKTOKEN}\"},
  \"ai\":{\"token\":\"${AITOKEN}\",\"api_key\":\"sk-test\"}
}")"

REDACTED="$(curl -sf -b "${COOKIE}" "${BASE}/api/settings")"
echo "${REDACTED}" | python3 -c '
import sys, json
d = json.load(sys.stdin)
assert d["air"]["token"] == "********", d["air"]
assert d["desk"]["token"] == "********", d["desk"]
assert d["ai"]["token"] == "********" and d["ai"]["api_key"] == "********", d["ai"]
assert d["ezviz"]["enabled"] is False and d["ezviz"]["app_secret"] == "********", d["ezviz"]
assert d["automations"]["wecom_secret"] == "********" and d["automations"]["notify_delay_minutes"] == 15, d["automations"]
assert d["weather"]["cold_threshold_c"] == 0, d["weather"]
print("redaction check OK")
'

# Round-trip PUT with "********" must preserve real tokens
curl -sf -b "${COOKIE}" -X PUT "${BASE}/api/settings" -H 'Content-Type: application/json' -d "${REDACTED}" >/dev/null

say "ingest(no auth): $(curl -s -o /dev/null -w '%{http_code}' -X POST "${BASE}/api/ingest/air" -d '{"pm25":12}')"
say "ingest(bad):     $(curl -s -o /dev/null -w '%{http_code}' -X POST "${BASE}/api/ingest/air" -H 'Authorization: Bearer wrong' -d '{"pm25":12}')"
NOW_TS="$(date +%s)"
say "ingest(ok):      $(curl -sf -X POST "${BASE}/api/ingest/air" -H "Authorization: Bearer ${AIRTOKEN}" -d "{\"ts\":${NOW_TS},\"zone\":\"room\",\"pm25\":12,\"t_c\":26.4,\"rh\":55,\"presence\":true}")"
say "air list:        $(curl -sf -H "Authorization: Bearer ${AIRTOKEN}" "${BASE}/api/air?limit=5" | head -c 180)"
say "machine:         $(curl -sf -b "${COOKIE}" "${BASE}/api/machine" | head -c 180)"
say "summary:         $(curl -sf -b "${COOKIE}" "${BASE}/api/summary" | head -c 180)"

curl -sf -H "Authorization: Bearer ${DESKTOKEN}" "${BASE}/api/desk" | python3 -c '
import sys, json
d = json.load(sys.stdin)
assert d["ok"] is True and "bambu" in d and "air" in d and "pomodoro" in d and "server_time" in d, d.keys()
assert d["pm25"] == 12 and d["t_c"] == 26.4 and d["rh"] == 55 and d["presence"] is True, d
print("desk nested+flat contract OK")
'

say "pomo start:  $(curl -sf -H "Authorization: Bearer ${AITOKEN}" -X POST "${BASE}/api/pomodoro/action" -d '{"action":"start"}' | head -c 140)"
say "pomo pause:  $(curl -sf -H "Authorization: Bearer ${AITOKEN}" -X POST "${BASE}/api/pomodoro/action" -d '{"action":"pause"}' | head -c 140)"
say "pomo reset:  $(curl -sf -H "Authorization: Bearer ${AITOKEN}" -X POST "${BASE}/api/pomodoro/action" -d '{"action":"reset"}' | head -c 140)"
say "pomo get:    $(curl -sf -b "${COOKIE}" "${BASE}/api/pomodoro" | head -c 140)"

CAM_CODE="$(curl -s -o /dev/null -w '%{http_code}' -b "${COOKIE}" "${BASE}/api/camera")"
say "camera(disabled=400): ${CAM_CODE}"
[[ "${CAM_CODE}" == "400" ]]

say "logout:      $(curl -sf -b "${COOKIE}" -c "${COOKIE}" -X POST "${BASE}/api/logout")"
AFTER_CODE="$(curl -s -o /dev/null -w '%{http_code}' -b "${COOKIE}" "${BASE}/api/me")"
say "me(after logout=401): ${AFTER_CODE}"
[[ "${AFTER_CODE}" == "401" ]]

echo "SMOKE TEST PASSED"

