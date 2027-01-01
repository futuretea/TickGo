#!/usr/bin/env bash
set -euo pipefail

# Repeatable headless Chromium verification across desktop (1280x800),
# floating quick-add (560x160), and mobile (390x844) viewports using agent-browser.
# Usage: TICKGO_URL="http://localhost:53065" SHOT_DIR="/path/to/shots" [VERIFY_MUTATIONS=1] bash frontend/scripts/verify-browser.sh

URL="${TICKGO_URL:-http://localhost:53065}"
SHOT_DIR="${SHOT_DIR:-}"
VERIFY_MUTATIONS="${VERIFY_MUTATIONS:-0}"
SESSION="tickgo-verify-$(uuidgen | tr '[:upper:]' '[:lower:]' | cut -c1-8)"

cleanup() {
  agent-browser --session "$SESSION" close >/dev/null 2>&1 || true
}
trap cleanup EXIT

capture() {
  local name="$1"
  if [[ -n "$SHOT_DIR" ]]; then
    mkdir -p "$SHOT_DIR"
    agent-browser --session "$SESSION" screenshot "$SHOT_DIR/$name"
  fi
}

echo "SESSION=$SESSION TARGET=$URL VERIFY_MUTATIONS=$VERIFY_MUTATIONS"

echo "=== 1. DESKTOP 1280x800 AUDIT ==="
agent-browser --session "$SESSION" set viewport 1280 800
agent-browser --session "$SESSION" open "$URL/"
agent-browser --session "$SESSION" wait --load networkidle
agent-browser --session "$SESSION" wait 350
capture "desktop-tasks.png"

DESKTOP_AUDIT="$(cat <<'EOF' | agent-browser --session "$SESSION" eval --stdin
(() => {
  const docEl = document.documentElement;
  const overflowX = docEl.scrollWidth - docEl.clientWidth;
  const visibleButtons = Array.from(document.querySelectorAll('button')).filter(b => {
    const r = b.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  });
  const unnamedButtons = visibleButtons
    .filter(b => !(b.innerText || '').trim() && !b.getAttribute('aria-label') && !b.getAttribute('aria-labelledby'))
    .map(b => ({ title: b.getAttribute('title'), cls: b.className.slice(0, 60) }));
  const inputs = Array.from(document.querySelectorAll('input, textarea, select')).filter(i => {
    const r = i.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  });
  const unlabeledInputs = inputs
    .filter(i => !i.getAttribute('aria-label') && !i.getAttribute('aria-labelledby') && !(i.id && document.querySelector(`label[for="${CSS.escape(i.id)}"]`)) && !i.closest('label'))
    .map(i => ({ tag: i.tagName, placeholder: i.getAttribute('placeholder') }));
  const nestedInteractive = document.querySelectorAll('[role="button"] button, button button').length;
  const bareOutlineNone = Array.from(document.querySelectorAll('button, input, textarea, select'))
    .filter(el => {
      const cls = typeof el.className === 'string' ? el.className : '';
      return cls.includes('outline-none') && !cls.includes('focus-visible:ring') && !cls.includes('focus:ring') && !el.closest('[class*="focus-within:ring"]');
    }).length;
  return JSON.stringify({ overflowX, unnamedButtons, unlabeledInputs, nestedInteractive, bareOutlineNone });
})()
EOF
)"
echo "DESKTOP_AUDIT=$DESKTOP_AUDIT"

agent-browser --session "$SESSION" find role button click --name "日历"
agent-browser --session "$SESSION" wait 250
capture "desktop-calendar.png"
DESKTOP_CAL="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ view: "desktop-calendar", overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth, nestedInteractive: document.querySelectorAll("[role=\"button\"] button, button button").length })')"
echo "DESKTOP_CAL=$DESKTOP_CAL"

agent-browser --session "$SESSION" find role button click --name "周" --exact
agent-browser --session "$SESSION" wait 200
capture "desktop-calendar-week.png"
DESKTOP_CAL_WEEK="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ view: "desktop-calendar-week", overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth })')"
echo "DESKTOP_CAL_WEEK=$DESKTOP_CAL_WEEK"

agent-browser --session "$SESSION" find role button click --name "四象限"
agent-browser --session "$SESSION" wait 250
capture "desktop-quadrant.png"
DESKTOP_QUAD="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ view: "desktop-quadrant", overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth, hasEmptyDetailPlaceholder: document.body.innerText.includes("选择一个任务查看或编辑详情") })')"
echo "DESKTOP_QUAD=$DESKTOP_QUAD"

agent-browser --session "$SESSION" find role button click --name "番茄专注"
agent-browser --session "$SESSION" wait 250
capture "desktop-pomodoro.png"
DESKTOP_POMO="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ view: "desktop-pomodoro", overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth })')"
echo "DESKTOP_POMO=$DESKTOP_POMO"

echo "=== 2. DESKTOP SYNC & AI MODAL DIALOG + ESCAPE ==="
agent-browser --session "$SESSION" find role button click --name "自建云同步"
agent-browser --session "$SESSION" wait 250
capture "desktop-sync-modal.png"
SYNC_OPEN="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ hasDialog: !!document.querySelector("[role=dialog]"), ariaModal: document.querySelector("[role=dialog]")?.getAttribute("aria-modal") })')"
echo "SYNC_OPEN=$SYNC_OPEN"
agent-browser --session "$SESSION" press Escape
agent-browser --session "$SESSION" wait 200
SYNC_AFTER_ESC="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ dialogStillOpen: !!document.querySelector("[role=dialog]") })')"
echo "SYNC_AFTER_ESC=$SYNC_AFTER_ESC"

agent-browser --session "$SESSION" find role button click --name "AI 助手"
agent-browser --session "$SESSION" wait 250
agent-browser --session "$SESSION" find role button click --name "配置 AI 模型"
agent-browser --session "$SESSION" wait 250
capture "desktop-ai-modal.png"
AI_SETTINGS_AUDIT_JS='(() => {
  const dlgs = Array.from(document.querySelectorAll("[role=\"dialog\"]"));
  const dlg = dlgs[dlgs.length - 1] || null;
  const labelId = dlg?.getAttribute("aria-labelledby") || "";
  const labelText = labelId ? (document.getElementById(labelId)?.innerText || "").trim() : "";
  const bg = dlg ? getComputedStyle(dlg).backgroundColor : "";
  const overflowX = document.documentElement.scrollWidth - document.documentElement.clientWidth;
  const nestedInteractive = document.querySelectorAll("[role=\"button\"] button, button button").length;
  const unnamedButtons = Array.from((dlg || document).querySelectorAll("button"))
    .filter(b => { const r = b.getBoundingClientRect(); return r.width > 0 && r.height > 0; })
    .filter(b => !(b.innerText || b.getAttribute("aria-label") || "").trim())
    .map(b => b.outerHTML.slice(0, 80));
  const unlabeledInputs = Array.from((dlg || document).querySelectorAll("input,select,textarea"))
    .filter(i => { const r = i.getBoundingClientRect(); return r.width > 0 && r.height > 0; })
    .filter(i => !(i.getAttribute("aria-label") || (i.id && document.querySelector(`label[for="${i.id}"]`)) || i.closest("label")))
    .map(i => i.outerHTML.slice(0, 80));
  const bareOutlineNone = Array.from((dlg || document).querySelectorAll("button,input,select,textarea,summary"))
    .filter(el => el.className && String(el.className).includes("outline-none") && !String(el.className).includes("focus-visible:ring"))
    .length;
  const tablist = (dlg || document).querySelector("[role=\"tablist\"]");
  const tablistRect = tablist ? tablist.getBoundingClientRect() : null;
  const tabEls = Array.from((dlg || document).querySelectorAll("[role=\"tab\"]"));
  const tabTops = new Set(tabEls.map(t => Math.round(t.getBoundingClientRect().top)));
  const tabsClipped = tablistRect
    ? tabEls.filter(t => {
        const r = t.getBoundingClientRect();
        return r.left < tablistRect.left - 1 || r.right > tablistRect.right + 1;
      }).length
    : 0;
  const smallTargets = Array.from((dlg || document).querySelectorAll("button,summary"))
    .filter(b => { const r = b.getBoundingClientRect(); return r.width > 0 && r.height > 0; })
    .map(b => { const r = b.getBoundingClientRect(); return { label: (b.getAttribute("aria-label") || b.innerText || "").trim().slice(0, 30), w: Math.round(r.width), h: Math.round(r.height) }; })
    .filter(x => x.w < 40 || x.h < 40);
  const backdrop = dlg?.parentElement;
  const backdropPadTop = backdrop ? getComputedStyle(backdrop).paddingTop : "";
  const backdropPadBottom = backdrop ? getComputedStyle(backdrop).paddingBottom : "";
  return JSON.stringify({ hasDialog: !!dlg, ariaModal: dlg?.getAttribute("aria-modal"), labelText, bg, backdropPadTop, backdropPadBottom, overflowX, nestedInteractive, unnamedButtons, unlabeledInputs, bareOutlineNone, tabCount: tabEls.length, tabRowCount: tabTops.size, tabsClipped, smallTargetsUnder40px: smallTargets });
})()'
AI_DESKTOP="$(agent-browser --session "$SESSION" eval "$AI_SETTINGS_AUDIT_JS")"
echo "AI_DESKTOP=$AI_DESKTOP"
agent-browser --session "$SESSION" set media dark
agent-browser --session "$SESSION" wait 200
capture "desktop-ai-modal-dark.png"
AI_DESKTOP_DARK="$(agent-browser --session "$SESSION" eval "$AI_SETTINGS_AUDIT_JS")"
echo "AI_DESKTOP_DARK=$AI_DESKTOP_DARK"
agent-browser --session "$SESSION" set media light
agent-browser --session "$SESSION" wait 150
agent-browser --session "$SESSION" press Escape
agent-browser --session "$SESSION" wait 200
AI_DESKTOP_ESC="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ dialogStillOpen: !!document.querySelector("[role=dialog]") })')"
echo "AI_DESKTOP_ESC=$AI_DESKTOP_ESC"
agent-browser --session "$SESSION" find role button click --name "关闭 AI 助手"
agent-browser --session "$SESSION" wait 150

echo "=== 3. DESKTOP #quickadd SAME-DOC HASH + FRESH LOAD ==="
agent-browser --session "$SESSION" set viewport 560 160
agent-browser --session "$SESSION" open "$URL/#quickadd"
agent-browser --session "$SESSION" wait 300
capture "desktop-quickadd.png"
QUICKADD_AUDIT="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ hasQuickAddInput: !!document.querySelector("input[name=desktopQuickAdd]"), overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth, overflowY: document.documentElement.scrollHeight - document.documentElement.clientHeight })')"
echo "QUICKADD_AUDIT=$QUICKADD_AUDIT"

echo "=== 4. MOBILE 390x844 AUDIT ==="
agent-browser --session "$SESSION" set viewport 390 844
agent-browser --session "$SESSION" open "$URL/"
agent-browser --session "$SESSION" wait --load networkidle
agent-browser --session "$SESSION" wait 350
capture "mobile-tasks.png"

MOBILE_AUDIT="$(cat <<'EOF' | agent-browser --session "$SESSION" eval --stdin
(() => {
  const overflowX = document.documentElement.scrollWidth - document.documentElement.clientWidth;
  const visibleButtons = Array.from(document.querySelectorAll('button')).filter(b => {
    const r = b.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  });
  const smallTargets = visibleButtons
    .map(b => {
      const r = b.getBoundingClientRect();
      return { label: (b.getAttribute('aria-label') || b.innerText || '').trim().slice(0, 30), w: Math.round(r.width), h: Math.round(r.height) };
    })
    .filter(x => x.w < 40 || x.h < 40);
  const inlineInput = document.querySelector('input[name="quickTaskTitle"]');
  const inlineRect = inlineInput ? inlineInput.getBoundingClientRect() : null;
  const inlineQuickAddVisible = Boolean(inlineRect && inlineRect.width > 0 && inlineRect.height > 0);
  return JSON.stringify({ overflowX, visibleButtons: visibleButtons.length, smallTargetsUnder40px: smallTargets, inlineQuickAddVisible });
})()
EOF
)"
echo "MOBILE_AUDIT=$MOBILE_AUDIT"

echo "=== 5. MOBILE QUICKADD SHEET DIALOG + ESCAPE ==="
agent-browser --session "$SESSION" find role button click --name "快速添加任务"
agent-browser --session "$SESSION" wait 250
capture "mobile-quickadd.png"
SHEET_OPEN="$(cat <<'EOF' | agent-browser --session "$SESSION" eval --stdin
(() => {
  const dlg = document.querySelector("[role=dialog]");
  const smallTargets = Array.from((dlg || document).querySelectorAll("button"))
    .filter(b => { const r = b.getBoundingClientRect(); return r.width > 0 && r.height > 0; })
    .map(b => { const r = b.getBoundingClientRect(); return { label: (b.getAttribute("aria-label") || b.innerText || "").trim().slice(0, 30), w: Math.round(r.width), h: Math.round(r.height) }; })
    .filter(x => x.w < 40 || x.h < 40);
  return JSON.stringify({
    hasDialog: !!dlg,
    ariaModal: dlg?.getAttribute("aria-modal"),
    padBottom: dlg ? getComputedStyle(dlg).paddingBottom : "",
    hasPriorityGroup: !!document.querySelector('[role="group"][aria-label="选择优先级"]'),
    hasDueGroup: !!document.querySelector('[role="group"][aria-label="选择截止日期"]'),
    smallTargetsUnder40px: smallTargets,
  });
})()
EOF
)"
echo "SHEET_OPEN=$SHEET_OPEN"
agent-browser --session "$SESSION" press Escape
agent-browser --session "$SESSION" wait 200
SHEET_AFTER_ESC="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ dialogStillOpen: !!document.querySelector("[role=dialog]") })')"
echo "SHEET_AFTER_ESC=$SHEET_AFTER_ESC"

echo "=== 6. MOBILE DRAWER OPAQUE + DIALOG + ESCAPE + COMPLETED FAB ==="
agent-browser --session "$SESSION" find role button click --name "打开侧边栏"
agent-browser --session "$SESSION" wait 250
capture "mobile-drawer.png"
DRAWER_OPEN="$(cat <<'EOF' | agent-browser --session "$SESSION" eval --stdin
(() => {
  const dlg = document.querySelector("[role=dialog]");
  const smallTargets = Array.from((dlg || document).querySelectorAll("button"))
    .filter(b => { const r = b.getBoundingClientRect(); return r.width > 0 && r.height > 0; })
    .map(b => { const r = b.getBoundingClientRect(); return { label: (b.getAttribute("aria-label") || b.innerText || "").trim().slice(0, 30), w: Math.round(r.width), h: Math.round(r.height) }; })
    .filter(x => x.w < 40 || x.h < 40);
  return JSON.stringify({ hasDialog: !!dlg, ariaModal: dlg?.getAttribute("aria-modal"), bg: dlg ? getComputedStyle(dlg).backgroundColor : "", smallTargetsUnder40px: smallTargets });
})()
EOF
)"
echo "DRAWER_OPEN=$DRAWER_OPEN"
agent-browser --session "$SESSION" find role button click --name "已完成" --exact
agent-browser --session "$SESSION" wait 200
MOBILE_COMPLETED="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ fabPresent: !!document.querySelector("button[aria-label=\"快速添加任务\"]") })')"
echo "MOBILE_COMPLETED=$MOBILE_COMPLETED"
agent-browser --session "$SESSION" find role button click --name "今天" --exact
agent-browser --session "$SESSION" wait 200
agent-browser --session "$SESSION" find role button click --name "打开侧边栏"
agent-browser --session "$SESSION" wait 200
agent-browser --session "$SESSION" find role button click --name "AI 助手"
agent-browser --session "$SESSION" wait 250
agent-browser --session "$SESSION" find role button click --name "配置 AI 模型"
agent-browser --session "$SESSION" wait 250
capture "mobile-ai-modal.png"
AI_MOBILE="$(agent-browser --session "$SESSION" eval "$AI_SETTINGS_AUDIT_JS")"
echo "AI_MOBILE=$AI_MOBILE"
agent-browser --session "$SESSION" set media dark
agent-browser --session "$SESSION" wait 200
capture "mobile-ai-modal-dark.png"
AI_MOBILE_DARK="$(agent-browser --session "$SESSION" eval "$AI_SETTINGS_AUDIT_JS")"
echo "AI_MOBILE_DARK=$AI_MOBILE_DARK"
agent-browser --session "$SESSION" set media light
agent-browser --session "$SESSION" wait 150
agent-browser --session "$SESSION" press Escape
agent-browser --session "$SESSION" wait 200
agent-browser --session "$SESSION" press Escape
agent-browser --session "$SESSION" wait 200
AI_MOBILE_ESC="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ dialogStillOpen: !!document.querySelector("[role=dialog]") })')"
echo "AI_MOBILE_ESC=$AI_MOBILE_ESC"

agent-browser --session "$SESSION" find role button click --name "打开侧边栏"
agent-browser --session "$SESSION" wait 200
agent-browser --session "$SESSION" press Escape
agent-browser --session "$SESSION" wait 200
DRAWER_AFTER_ESC="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ dialogStillOpen: !!document.querySelector("[role=dialog]") })')"
echo "DRAWER_AFTER_ESC=$DRAWER_AFTER_ESC"

echo "=== 7. MOBILE CALENDAR, QUADRANT & POMODORO ==="
agent-browser --session "$SESSION" find role button click --name "日历"
agent-browser --session "$SESSION" wait 250
capture "mobile-calendar.png"
MOBILE_CAL="$(cat <<'EOF' | agent-browser --session "$SESSION" eval --stdin
(() => {
  const overflowX = document.documentElement.scrollWidth - document.documentElement.clientWidth;
  const visibleButtons = Array.from(document.querySelectorAll('button')).filter(b => {
    const r = b.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  });
  const smallTargets = visibleButtons
    .map(b => {
      const r = b.getBoundingClientRect();
      return { label: (b.getAttribute('aria-label') || b.innerText || '').trim().slice(0, 30), w: Math.round(r.width), h: Math.round(r.height) };
    })
    .filter(x => x.w < 40 || x.h < 40);
  return JSON.stringify({ view: "mobile-calendar", overflowX, smallTargetsUnder40px: smallTargets, headerButtons: Array.from(document.querySelectorAll("header button")).map(b => b.getAttribute("aria-label") || b.innerText.trim()) });
})()
EOF
)"
echo "MOBILE_CAL=$MOBILE_CAL"

agent-browser --session "$SESSION" find role button click --name "四象限"
agent-browser --session "$SESSION" wait 250
capture "mobile-quadrant.png"
MOBILE_QUAD="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ view: "mobile-quadrant", overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth, headerButtons: Array.from(document.querySelectorAll("header button")).map(b => b.getAttribute("aria-label") || b.innerText.trim()), fabPresent: !!document.querySelector("button[aria-label=\"快速添加任务\"]") })')"
echo "MOBILE_QUAD=$MOBILE_QUAD"

agent-browser --session "$SESSION" find role button click --name "番茄专注"
agent-browser --session "$SESSION" wait 250
capture "mobile-pomodoro.png"
MOBILE_POMO="$(cat <<'EOF' | agent-browser --session "$SESSION" eval --stdin
(() => {
  const smallTargets = Array.from(document.querySelectorAll("button"))
    .filter(b => { const r = b.getBoundingClientRect(); return r.width > 0 && r.height > 0; })
    .map(b => { const r = b.getBoundingClientRect(); return { label: (b.getAttribute("aria-label") || b.innerText || "").trim().slice(0, 30), w: Math.round(r.width), h: Math.round(r.height) }; })
    .filter(x => x.w < 40 || x.h < 40);
  return JSON.stringify({ view: "mobile-pomodoro", overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth, headerButtons: Array.from(document.querySelectorAll("header button")).map(b => b.getAttribute("aria-label") || b.innerText.trim()), smallTargetsUnder40px: smallTargets });
})()
EOF
)"
echo "MOBILE_POMO=$MOBILE_POMO"

agent-browser --session "$SESSION" find role button click --name "打开同步设置"
agent-browser --session "$SESSION" wait 250
capture "mobile-sync-modal.png"
MOBILE_SYNC="$(cat <<'EOF' | agent-browser --session "$SESSION" eval --stdin
(() => {
  const dlg = document.querySelector("[role=dialog]");
  const backdrop = dlg?.parentElement;
  const smallTargets = Array.from((dlg || document).querySelectorAll("button"))
    .filter(b => { const r = b.getBoundingClientRect(); return r.width > 0 && r.height > 0; })
    .map(b => { const r = b.getBoundingClientRect(); return { label: (b.getAttribute("aria-label") || b.innerText || "").trim().slice(0, 30), w: Math.round(r.width), h: Math.round(r.height) }; })
    .filter(x => x.w < 40 || x.h < 40);
  return JSON.stringify({ hasDialog: !!dlg, backdropPadTop: backdrop ? getComputedStyle(backdrop).paddingTop : "", backdropPadBottom: backdrop ? getComputedStyle(backdrop).paddingBottom : "", smallTargetsUnder40px: smallTargets });
})()
EOF
)"
echo "MOBILE_SYNC=$MOBILE_SYNC"
agent-browser --session "$SESSION" press Escape
agent-browser --session "$SESSION" wait 200

echo "=== 8. CONSOLE ERRORS ==="
ERRORS="$(agent-browser --session "$SESSION" errors 2>&1 || true)"
echo "PAGE_ERRORS=$ERRORS"

python3 - "$DESKTOP_AUDIT" "$DESKTOP_CAL" "$DESKTOP_CAL_WEEK" "$DESKTOP_QUAD" "$DESKTOP_POMO" "$SYNC_OPEN" "$SYNC_AFTER_ESC" "$AI_DESKTOP" "$AI_DESKTOP_DARK" "$AI_DESKTOP_ESC" "$QUICKADD_AUDIT" "$MOBILE_AUDIT" "$SHEET_OPEN" "$SHEET_AFTER_ESC" "$DRAWER_OPEN" "$MOBILE_COMPLETED" "$AI_MOBILE" "$AI_MOBILE_DARK" "$AI_MOBILE_ESC" "$DRAWER_AFTER_ESC" "$MOBILE_CAL" "$MOBILE_QUAD" "$MOBILE_POMO" "$MOBILE_SYNC" "$ERRORS" <<'PY'
import json, sys

def parse(raw):
    s = raw.strip()
    v = json.loads(s)
    if isinstance(v, str):
        v = json.loads(v)
    return v

(
    desktop, desktop_cal, desktop_cal_week, desktop_quad, desktop_pomo, sync_open, sync_esc,
    ai_desktop, ai_desktop_dark, ai_desktop_esc, quickadd,
    mobile, sheet_open, sheet_esc, drawer_open, mobile_completed,
    ai_mobile, ai_mobile_dark, ai_mobile_esc, drawer_esc,
    mobile_cal, mobile_quad, mobile_pomo, mobile_sync,
) = [parse(a) for a in sys.argv[1:25]]
errors = sys.argv[25].strip()

assert desktop["overflowX"] == 0, f"Desktop overflowX={desktop['overflowX']}"
assert desktop["unnamedButtons"] == [], f"Unnamed buttons: {desktop['unnamedButtons']}"
assert desktop["unlabeledInputs"] == [], f"Unlabeled inputs: {desktop['unlabeledInputs']}"
assert desktop["nestedInteractive"] == 0, f"Nested interactive: {desktop['nestedInteractive']}"
assert desktop["bareOutlineNone"] == 0, f"Bare outline-none: {desktop['bareOutlineNone']}"

assert desktop_cal["overflowX"] == 0 and desktop_cal["nestedInteractive"] == 0, f"Desktop calendar failed: {desktop_cal}"
assert desktop_cal_week["overflowX"] == 0, f"Desktop calendar week failed: {desktop_cal_week}"
assert desktop_quad["overflowX"] == 0, f"Desktop quadrant overflow: {desktop_quad}"
assert not desktop_quad["hasEmptyDetailPlaceholder"], f"Empty detail pane should not reserve space in Quadrant: {desktop_quad}"
assert desktop_pomo["overflowX"] == 0, f"Desktop pomodoro overflow: {desktop_pomo}"

assert sync_open["hasDialog"] and sync_open["ariaModal"] == "true", f"SyncModal ARIA failed: {sync_open}"
assert not sync_esc["dialogStillOpen"], f"SyncModal did not close on Escape: {sync_esc}"

for name, ai_state, expected_tab_rows in (
    ("ai_desktop", ai_desktop, 4),
    ("ai_desktop_dark", ai_desktop_dark, 4),
    ("ai_mobile", ai_mobile, 1),
    ("ai_mobile_dark", ai_mobile_dark, 1),
):
    assert ai_state["hasDialog"] and ai_state["ariaModal"] == "true", f"{name} ARIA failed: {ai_state}"
    assert ai_state["labelText"] == "设置", f"{name} missing unified settings dialog title: {ai_state}"
    assert ai_state["bg"] not in ("", "rgba(0, 0, 0, 0)", "transparent"), f"{name} bg not opaque: {ai_state}"
    assert ai_state["backdropPadTop"] not in ("", "0px"), f"{name} backdrop top padding collapsed: {ai_state}"
    assert ai_state["backdropPadBottom"] not in ("", "0px"), f"{name} backdrop bottom padding collapsed: {ai_state}"
    assert ai_state["overflowX"] == 0, f"{name} overflowX={ai_state['overflowX']}"
    assert ai_state["nestedInteractive"] == 0, f"{name} nestedInteractive: {ai_state}"
    assert ai_state["unnamedButtons"] == [], f"{name} unnamedButtons: {ai_state['unnamedButtons']}"
    assert ai_state["unlabeledInputs"] == [], f"{name} unlabeledInputs: {ai_state['unlabeledInputs']}"
    assert ai_state["bareOutlineNone"] == 0, f"{name} bareOutlineNone: {ai_state}"
    assert ai_state["tabCount"] == 4 and ai_state["tabRowCount"] == expected_tab_rows, f"{name} unexpected tab layout: {ai_state}"
    assert ai_state["tabsClipped"] == 0, f"{name} clipped {ai_state['tabsClipped']} tab(s) outside tablist: {ai_state}"
    assert ai_state["smallTargetsUnder40px"] == [], f"{name} small targets (<40px): {ai_state['smallTargetsUnder40px']}"

assert ai_desktop_dark["bg"] != ai_desktop["bg"], f"Desktop AI modal did not switch theme bg: light={ai_desktop['bg']} dark={ai_desktop_dark['bg']}"
assert ai_mobile_dark["bg"] != ai_mobile["bg"], f"Mobile AI modal did not switch theme bg: light={ai_mobile['bg']} dark={ai_mobile_dark['bg']}"

assert not ai_desktop_esc["dialogStillOpen"], f"AI modal did not close on Escape: {ai_desktop_esc}"

assert quickadd["hasQuickAddInput"], f"#quickadd hash routing failed: {quickadd}"
assert quickadd["overflowX"] == 0 and quickadd["overflowY"] == 0, f"#quickadd overflow: {quickadd}"

assert mobile["overflowX"] == 0, f"Mobile overflowX={mobile['overflowX']}"
assert mobile["smallTargetsUnder40px"] == [], f"Mobile small targets (<40px): {mobile['smallTargetsUnder40px']}"
assert not mobile["inlineQuickAddVisible"], f"Mobile inline quickadd should be hidden on <md: {mobile}"

assert sheet_open["hasDialog"] and sheet_open["ariaModal"] == "true", f"Sheet ARIA failed: {sheet_open}"
assert sheet_open["padBottom"] != "0px", f"Sheet bottom padding collapsed to 0px: {sheet_open}"
assert sheet_open["hasPriorityGroup"] and sheet_open["hasDueGroup"], f"Sheet missing structured controls: {sheet_open}"
assert sheet_open["smallTargetsUnder40px"] == [], f"Sheet small targets (<40px): {sheet_open['smallTargetsUnder40px']}"
assert not sheet_esc["dialogStillOpen"], f"Sheet did not close on Escape: {sheet_esc}"

assert drawer_open["hasDialog"] and drawer_open["ariaModal"] == "true", f"Drawer ARIA failed: {drawer_open}"
assert drawer_open["bg"] not in ("", "rgba(0, 0, 0, 0)", "transparent"), f"Drawer bg not opaque: {drawer_open}"
assert drawer_open["smallTargetsUnder40px"] == [], f"Mobile drawer small targets (<40px): {drawer_open['smallTargetsUnder40px']}"
assert not mobile_completed["fabPresent"], f"FAB should be hidden in Completed view: {mobile_completed}"
assert not ai_mobile_esc["dialogStillOpen"], f"AI modal mobile did not close on Escape: {ai_mobile_esc}"
assert not drawer_esc["dialogStillOpen"], f"Drawer did not close on Escape: {drawer_esc}"

assert mobile_cal["overflowX"] == 0 and mobile_cal["smallTargetsUnder40px"] == [], f"Mobile calendar failed: {mobile_cal}"
assert "打开同步设置" in mobile_cal["headerButtons"], f"Mobile calendar missing sync button: {mobile_cal}"
assert mobile_quad["overflowX"] == 0 and not mobile_quad["fabPresent"], f"Mobile quadrant failed: {mobile_quad}"
assert "打开同步设置" in mobile_quad["headerButtons"], f"Mobile quadrant missing sync button: {mobile_quad}"
assert mobile_pomo["overflowX"] == 0 and "打开同步设置" in mobile_pomo["headerButtons"], f"Mobile pomodoro failed: {mobile_pomo}"
assert mobile_pomo["smallTargetsUnder40px"] == [], f"Mobile pomodoro small targets (<40px): {mobile_pomo['smallTargetsUnder40px']}"
assert mobile_sync["hasDialog"] and mobile_sync["backdropPadTop"] not in ("", "0px") and mobile_sync["backdropPadBottom"] not in ("", "0px"), f"Mobile sync modal safe padding failed: {mobile_sync}"
assert mobile_sync["smallTargetsUnder40px"] == [], f"Mobile sync modal small targets (<40px): {mobile_sync['smallTargetsUnder40px']}"
assert errors == "", f"Console/page errors detected: {errors}"

print("ALL BROWSER ASSERTIONS PASSED!")
PY

if [[ "$VERIFY_MUTATIONS" != "1" ]]; then
  exit 0
fi

echo "=== 9. INTERACTIVE E2E: POPULATED QUADRANT, CROSS-VIEW SEARCH, STACKED ESCAPE & OVERLAY ALERT ==="
agent-browser --session "$SESSION" set viewport 1280 800
agent-browser --session "$SESSION" open "$URL/"
agent-browser --session "$SESSION" wait --load networkidle
agent-browser --session "$SESSION" wait 350

LONG_TITLE="验证超长连续文本不会横向溢出_$(printf 'A%.0s' {1..160}) !高 #工作"
agent-browser --session "$SESSION" fill 'input[name="quickTaskTitle"]' "$LONG_TITLE"
agent-browser --session "$SESSION" press Enter
agent-browser --session "$SESSION" wait 350
capture "desktop-task-detail.png"

agent-browser --session "$SESSION" fill 'input[name="quickTaskTitle"]' "准备架构评审材料 !中"
agent-browser --session "$SESSION" press Enter
agent-browser --session "$SESSION" wait 350

# Check populated Quadrant layout across 1200x780, 1024x768, 1280x800, and 390x844
agent-browser --session "$SESSION" find role button click --name "四象限"
agent-browser --session "$SESSION" wait 300
agent-browser --session "$SESSION" eval 'document.querySelector("button[aria-label=\"关闭详情\"]")?.click()' >/dev/null
agent-browser --session "$SESSION" wait 200

QUAD_CHECK_JS='(() => {
  const overflowX = document.documentElement.scrollWidth - document.documentElement.clientWidth;
  const rows = Array.from(document.querySelectorAll("select[aria-label^=\"调整\"]")).map(sel => {
    const row = sel.parentElement;
    const card = sel.closest("div.rounded-2xl");
    const titleBtn = row.querySelectorAll("button")[1];
    const tr = titleBtn.getBoundingClientRect();
    const sr = sel.getBoundingClientRect();
    const cr = card.getBoundingClientRect();
    return { titleW: Math.round(tr.width), selectW: Math.round(sr.width), selectClipsRight: sr.right > cr.right + 1 };
  });
  return JSON.stringify({ w: window.innerWidth, overflowX, rows });
})()'

agent-browser --session "$SESSION" set viewport 1200 780
agent-browser --session "$SESSION" wait 250
capture "desktop-quadrant-populated-1200.png"
QUAD_1200="$(agent-browser --session "$SESSION" eval "$QUAD_CHECK_JS")"
echo "QUAD_1200=$QUAD_1200"

agent-browser --session "$SESSION" set viewport 1024 768
agent-browser --session "$SESSION" wait 250
capture "desktop-quadrant-populated-1024.png"
QUAD_1024="$(agent-browser --session "$SESSION" eval "$QUAD_CHECK_JS")"
echo "QUAD_1024=$QUAD_1024"

# Open a task detail in Quadrant at 1024px too -> container query switches cleanly to 1-col with wide cards!
agent-browser --session "$SESSION" find text "准备架构评审材料" click
agent-browser --session "$SESSION" wait 250
QUAD_1024_DETAIL="$(agent-browser --session "$SESSION" eval "$QUAD_CHECK_JS")"
echo "QUAD_1024_DETAIL=$QUAD_1024_DETAIL"

# Open a task detail in Calendar at 1024x768 -> @container switches MonthGrid to compact mode with 0 overflow
agent-browser --session "$SESSION" find role button click --name "日历"
agent-browser --session "$SESSION" wait 250
agent-browser --session "$SESSION" find text "准备架构评审材料" click
agent-browser --session "$SESSION" wait 250
capture "desktop-calendar-1024-detail.png"
CAL_1024_DETAIL="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ w: window.innerWidth, overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth, hasDetail: !!document.querySelector("textarea[name=taskTitle]") })')"
echo "CAL_1024_DETAIL=$CAL_1024_DETAIL"
agent-browser --session "$SESSION" find role button click --name "关闭详情" || true
agent-browser --session "$SESSION" wait 150

# G1: Desktop 1200x780 & 1280x800 Calendar Week 7-day grid coexistence with right rail + collapsible sidebar
CAL_WEEK_COEXIST_JS='(() => {
  const overflowX = document.documentElement.scrollWidth - document.documentElement.clientWidth;
  const hasTimeline = Array.from(document.querySelectorAll("div")).some(
    el => (el.textContent || "").trim() === "09:00" && el.getBoundingClientRect().width > 0
  );
  const hasRightRail = !!document.querySelector("textarea[name=taskTitle]") || !!document.querySelector("[aria-label=\"关闭 AI 助手\"]");
  return JSON.stringify({ w: window.innerWidth, overflowX, hasTimeline, hasRightRail });
})()'

agent-browser --session "$SESSION" set viewport 1200 780
agent-browser --session "$SESSION" find role button click --name "周" --exact
agent-browser --session "$SESSION" wait 250
agent-browser --session "$SESSION" find text "准备架构评审材料" click
agent-browser --session "$SESSION" wait 250
capture "desktop-calendar-week-1200-detail.png"
CAL_WEEK_1200="$(agent-browser --session "$SESSION" eval "$CAL_WEEK_COEXIST_JS")"
echo "CAL_WEEK_1200=$CAL_WEEK_1200"

agent-browser --session "$SESSION" set viewport 1280 800
agent-browser --session "$SESSION" wait 250
capture "desktop-calendar-week-1280-detail.png"
CAL_WEEK_1280="$(agent-browser --session "$SESSION" eval "$CAL_WEEK_COEXIST_JS")"
echo "CAL_WEEK_1280=$CAL_WEEK_1280"

agent-browser --session "$SESSION" find role button click --name "收起侧边栏"
agent-browser --session "$SESSION" wait 200
SIDEBAR_COLLAPSED="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ expandVisible: !!document.querySelector("button[aria-label=\"展开侧边栏\"]"), collapsePresent: !!document.querySelector("button[aria-label=\"收起侧边栏\"]") })')"
echo "SIDEBAR_COLLAPSED=$SIDEBAR_COLLAPSED"
agent-browser --session "$SESSION" find role button click --name "展开侧边栏"
agent-browser --session "$SESSION" wait 200
SIDEBAR_EXPANDED="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ collapsePresent: !!document.querySelector("button[aria-label=\"收起侧边栏\"]") })')"
echo "SIDEBAR_EXPANDED=$SIDEBAR_EXPANDED"
agent-browser --session "$SESSION" find role button click --name "关闭详情" || true
agent-browser --session "$SESSION" wait 150

# Cross-view search from Calendar preserves query and displays matching results
agent-browser --session "$SESSION" set viewport 1280 800
agent-browser --session "$SESSION" wait 200
agent-browser --session "$SESSION" fill 'input[name="search"]' "架构评审"
agent-browser --session "$SESSION" press Enter
agent-browser --session "$SESSION" wait 350
CROSS_SEARCH="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ searchVal: document.querySelector("input[name=search]")?.value, heading: document.querySelector("h1")?.innerText, hasMatch: document.body.innerText.includes("准备架构评审材料") })')"
echo "CROSS_SEARCH=$CROSS_SEARCH"
agent-browser --session "$SESSION" find role button click --name "清除搜索"
agent-browser --session "$SESSION" wait 250

# Confirm delete modal capture on desktop
agent-browser --session "$SESSION" find role button click --name "今天"
agent-browser --session "$SESSION" wait 250
agent-browser --session "$SESSION" find text "验证超长连续文本不会横向溢出" click
agent-browser --session "$SESSION" wait 250
agent-browser --session "$SESSION" find role button click --name "删除任务" --exact
agent-browser --session "$SESSION" wait 200
capture "desktop-confirm-delete.png"
agent-browser --session "$SESSION" press Escape
agent-browser --session "$SESSION" wait 150

# Mobile 390x844: long text, populated quadrant, stacked Escape, and error visibility over compact DetailPaneHost
agent-browser --session "$SESSION" set viewport 390 844
agent-browser --session "$SESSION" open "$URL/"
agent-browser --session "$SESSION" wait --load networkidle
agent-browser --session "$SESSION" wait 350
capture "mobile-long-text.png"
MOBILE_LONG="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth })')"
echo "MOBILE_LONG=$MOBILE_LONG"

# Open full-screen mobile detail dialog -> verify touch targets >=40px -> click Delete (ConfirmDialog opens) -> Escape closes ONLY ConfirmDialog!
agent-browser --session "$SESSION" find text "准备架构评审材料" click
agent-browser --session "$SESSION" wait 250
MOBILE_DETAIL="$(cat <<'EOF' | agent-browser --session "$SESSION" eval --stdin
(() => {
  const dlg = document.querySelector("[role=dialog][aria-label=\"任务详情\"]");
  const smallTargets = Array.from((dlg || document).querySelectorAll("button"))
    .filter(b => { const r = b.getBoundingClientRect(); return r.width > 0 && r.height > 0; })
    .map(b => { const r = b.getBoundingClientRect(); return { label: (b.getAttribute("aria-label") || b.innerText || "").trim().slice(0, 30), w: Math.round(r.width), h: Math.round(r.height) }; })
    .filter(x => x.w < 40 || x.h < 40);
  return JSON.stringify({ hasDetailDialog: !!dlg, smallTargetsUnder40px: smallTargets });
})()
EOF
)"
echo "MOBILE_DETAIL=$MOBILE_DETAIL"
agent-browser --session "$SESSION" find role button click --name "删除任务" --exact
agent-browser --session "$SESSION" wait 200
agent-browser --session "$SESSION" press Escape
agent-browser --session "$SESSION" wait 200
STACKED_ESC="$(agent-browser --session "$SESSION" eval 'JSON.stringify({ dialogsOpen: document.querySelectorAll("[role=dialog]").length, detailStillOpen: !!document.querySelector("[role=dialog][aria-label=\"任务详情\"]") })')"
echo "STACKED_ESC=$STACKED_ESC"

# Trigger invalid tag "#" inside compact TaskDetailPane -> verify role="alert" is top-visible (not occluded behind z-30 DetailPaneHost!), has non-zero top padding, and >=40px buttons
agent-browser --session "$SESSION" find role button click --name "+ 新建标签"
agent-browser --session "$SESSION" wait 150
agent-browser --session "$SESSION" fill 'input[name="inlineNewTag"]' "#"
agent-browser --session "$SESSION" press Enter
agent-browser --session "$SESSION" wait 300
OVERLAY_ALERT="$(cat <<'EOF' | agent-browser --session "$SESSION" eval --stdin
(() => {
  const alert = document.querySelector('[role="alert"]');
  if (!alert) return JSON.stringify({ hasAlert: false });
  const r = alert.getBoundingClientRect();
  const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
  const topVisible = !!hit && (alert === hit || alert.contains(hit));
  const wrapper = alert.parentElement;
  const padTop = wrapper ? getComputedStyle(wrapper).paddingTop : "";
  const smallTargets = Array.from(alert.querySelectorAll("button"))
    .filter(b => { const br = b.getBoundingClientRect(); return br.width > 0 && br.height > 0; })
    .map(b => { const br = b.getBoundingClientRect(); return { label: (b.getAttribute("aria-label") || b.innerText || "").trim().slice(0, 30), w: Math.round(br.width), h: Math.round(br.height) }; })
    .filter(x => x.w < 40 || x.h < 40);
  return JSON.stringify({ hasAlert: true, topVisible, padTop, smallTargetsUnder40px: smallTargets, text: alert.innerText.trim().slice(0, 60) });
})()
EOF
)"
echo "OVERLAY_ALERT=$OVERLAY_ALERT"
capture "mobile-overlay-alert.png"

agent-browser --session "$SESSION" find role button click --name "关闭错误提示"
agent-browser --session "$SESSION" wait 150
agent-browser --session "$SESSION" find role button click --name "关闭详情"
agent-browser --session "$SESSION" wait 200
agent-browser --session "$SESSION" find role button click --name "四象限"
agent-browser --session "$SESSION" wait 250
capture "mobile-quadrant-populated.png"
QUAD_MOBILE="$(agent-browser --session "$SESSION" eval "$QUAD_CHECK_JS")"
MOBILE_QUAD_TARGETS="$(cat <<'EOF' | agent-browser --session "$SESSION" eval --stdin
(() => {
  const smallTargets = Array.from(document.querySelectorAll("button"))
    .filter(b => { const r = b.getBoundingClientRect(); return r.width > 0 && r.height > 0; })
    .map(b => { const r = b.getBoundingClientRect(); return { label: (b.getAttribute("aria-label") || b.innerText || "").trim().slice(0, 30), w: Math.round(r.width), h: Math.round(r.height) }; })
    .filter(x => x.w < 40 || x.h < 40);
  return JSON.stringify({ smallTargetsUnder40px: smallTargets });
})()
EOF
)"
echo "QUAD_MOBILE=$QUAD_MOBILE"
echo "MOBILE_QUAD_TARGETS=$MOBILE_QUAD_TARGETS"

E2E_ERRORS="$(agent-browser --session "$SESSION" errors 2>&1 || true)"
echo "E2E_PAGE_ERRORS=$E2E_ERRORS"

python3 - "$QUAD_1200" "$QUAD_1024" "$QUAD_1024_DETAIL" "$CAL_1024_DETAIL" "$CAL_WEEK_1200" "$CAL_WEEK_1280" "$SIDEBAR_COLLAPSED" "$SIDEBAR_EXPANDED" "$QUAD_MOBILE" "$CROSS_SEARCH" "$MOBILE_LONG" "$MOBILE_DETAIL" "$STACKED_ESC" "$OVERLAY_ALERT" "$MOBILE_QUAD_TARGETS" "$E2E_ERRORS" <<'PY'
import json, sys

def parse(raw):
    s = raw.strip()
    v = json.loads(s)
    if isinstance(v, str):
        v = json.loads(v)
    return v

q1200, q1024, q1024d, cal1024d, cal_w1200, cal_w1280, sb_col, sb_exp, qmob, csearch, mlong, mdetail, sesc, oalert, mquad_targets = [parse(a) for a in sys.argv[1:16]]
e2e_errors = sys.argv[16].strip()

for name, q in [("1200", q1200), ("1024", q1024), ("1024+detail", q1024d), ("mobile390", qmob)]:
    assert q["overflowX"] == 0, f"Quadrant {name} overflow: {q}"
    assert len(q["rows"]) >= 2, f"Quadrant {name} missing tasks: {q}"
    for row in q["rows"]:
        assert row["titleW"] >= 140, f"Quadrant {name} title too narrow ({row['titleW']}px): {q}"
        assert not row["selectClipsRight"], f"Quadrant {name} select clipped: {q}"

assert cal1024d["overflowX"] == 0 and cal1024d["hasDetail"], f"Calendar 1024+detail failed: {cal1024d}"
assert cal_w1200["overflowX"] == 0 and cal_w1200["hasTimeline"] and cal_w1200["hasRightRail"], f"Calendar Week 1200+detail lost 7-day grid: {cal_w1200}"
assert cal_w1280["overflowX"] == 0 and cal_w1280["hasTimeline"] and cal_w1280["hasRightRail"], f"Calendar Week 1280+detail lost 7-day grid: {cal_w1280}"
assert sb_col["expandVisible"] and not sb_col["collapsePresent"], f"Desktop sidebar collapse failed: {sb_col}"
assert sb_exp["collapsePresent"], f"Desktop sidebar expand failed: {sb_exp}"
assert csearch["searchVal"] == "架构评审" and csearch["hasMatch"], f"Cross-view search failed: {csearch}"
assert mlong["overflowX"] == 0, f"Mobile long text overflow: {mlong}"
assert mdetail["hasDetailDialog"] and mdetail["smallTargetsUnder40px"] == [], f"Mobile detail small targets (<40px): {mdetail}"
assert sesc["dialogsOpen"] == 1 and sesc["detailStillOpen"], f"Stacked Escape closed underlying detail: {sesc}"
assert oalert["hasAlert"] and oalert["topVisible"], f"Error alert occluded behind compact detail overlay: {oalert}"
assert oalert["padTop"] not in ("", "0px"), f"ToastBanner top safe padding collapsed: {oalert}"
assert oalert["smallTargetsUnder40px"] == [], f"ToastBanner small targets (<40px): {oalert}"
assert mquad_targets["smallTargetsUnder40px"] == [], f"Mobile populated quadrant small targets (<40px): {mquad_targets}"
assert e2e_errors == "", f"E2E page errors: {e2e_errors}"

print("ALL E2E + POPULATED QUADRANT + SEARCH + STACKED ESCAPE + OVERLAY ALERT ASSERTIONS PASSED!")
PY
