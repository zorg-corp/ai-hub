#!/usr/bin/env python3
import sys
import json
import os
import re
import glob
import math
import stat
import hashlib
import tempfile
from contextlib import contextmanager
from datetime import datetime, timezone, timedelta

try:
    import fcntl
except ImportError:
    fcntl = None


DEFAULT_IDLE_TIMEOUT_MIN = 15
STATE_VERSION = 1
EDIT_TOOL_NAMES = ("Edit", "MultiEdit", "Write")
TASK_PATH_MARKER = "/.ai-workspace/tasks/"
WORKSPACE_MARKER = "/.ai-workspace"
SPRINT_DIR_PATTERN = re.compile(r"^sprint-[0-9]{2,}$")
TASK_FILE_PATTERN = re.compile(r"^([0-9]{4,})(?:-.*)?\.md$")
STATE_LOCK_NAME = "time-tracking-state.lock"


def parse_frontmatter(text: str):
    match = re.match(r"^---\s*\n(.*?)\n---\s*\n(.*)$", text, re.DOTALL)
    if not match:
        return None, None
    return match.group(1), match.group(2)


def extract_field(yaml_text: str, key: str) -> str:
    m = re.search(rf"^{key}:\s*['\"]?([^'\"\n]+)['\"]?\s*$", yaml_text, re.MULTILINE)
    return m.group(1).strip() if m else ""


def get_block_lines(yaml_text: str, key: str):
    lines = yaml_text.splitlines()
    result = []
    in_block = False
    for line in lines:
        if re.match(rf"^{re.escape(key)}\s*:", line):
            in_block = True
            rest = line.split(":", 1)[1].strip()
            if rest and rest not in ("[]", "{}"):
                result.append(rest)
            continue
        if in_block:
            if line.startswith((" ", "\t")):
                result.append(line)
            elif not line.strip():
                continue
            else:
                break
    return result


def parse_intervals(yaml_text: str):
    intervals = []
    current = None
    for line in get_block_lines(yaml_text, "work_intervals"):
        s = line.strip()
        if s.startswith("- "):
            if current is not None:
                intervals.append(current)
            current = {}
            s = s[2:].strip()
        if current is None or ":" not in s:
            continue
        key, value = s.split(":", 1)
        current[key.strip().strip("'\"")] = value.strip().strip("'\"")
    if current is not None:
        intervals.append(current)
    return intervals


def parse_datetime(value: str):
    try:
        return datetime.fromisoformat(value)
    except (ValueError, TypeError):
        return None


def interval_seconds(item) -> float:
    if "start" not in item or "end" not in item:
        return 0.0
    t1 = parse_datetime(item["start"])
    t2 = parse_datetime(item["end"])
    if t1 is None or t2 is None:
        return 0.0
    try:
        diff = (t2 - t1).total_seconds()
    except TypeError:
        return 0.0
    return diff if diff > 0 else 0.0


def calc_total_minutes(intervals) -> float:
    total_sec = sum(interval_seconds(item) for item in intervals)
    return round(total_sec / 60.0, 2)


def calc_by_agent(intervals, fallback_agent: str):
    totals = {}
    for item in intervals:
        seconds = interval_seconds(item)
        if seconds <= 0:
            continue
        agent = item.get("agent") or fallback_agent
        totals[agent] = totals.get(agent, 0.0) + seconds / 60.0
    return {agent: round(minutes, 2) for agent, minutes in totals.items()}


def format_intervals_yaml(intervals) -> str:
    if not intervals:
        return "work_intervals: []"
    lines = ["work_intervals:"]
    for item in intervals:
        lines.append(f"  - start: \"{item['start']}\"")
        if "end" in item:
            lines.append(f"    end: \"{item['end']}\"")
        if item.get("agent"):
            safe_agent = item["agent"].replace("\\", "\\\\").replace('"', '\\"')
            lines.append(f"    agent: \"{safe_agent}\"")
    return "\n".join(lines)


def format_by_agent_yaml(by_agent) -> str:
    if not by_agent:
        return "by_agent: {}"
    lines = ["by_agent:"]
    for agent, minutes in by_agent.items():
        safe_agent = agent.replace("\\", "\\\\").replace('"', '\\"')
        lines.append(f"  \"{safe_agent}\": {minutes}")
    return "\n".join(lines)


def strip_field(yaml_text: str, key: str) -> str:
    lines = yaml_text.splitlines()
    result = []
    skipping = False
    for line in lines:
        if re.match(rf"^{re.escape(key)}\s*:", line):
            skipping = True
            continue
        if skipping:
            if line.startswith((" ", "\t")):
                continue
            skipping = False
        result.append(line)
    return "\n".join(result)


def lock_task(file_path: str):
    if fcntl is None:
        return None
    lock_dir = ensure_lock_dir(workspace_dir_for_task(file_path))
    lock_path = os.path.join(lock_dir, task_lock_name(file_path))
    fd = os.open(lock_path, os.O_CREAT | os.O_RDWR, 0o600)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX)
    except OSError:
        os.close(fd)
        raise
    return fd


def unlock_task(fd) -> None:
    if fd is None or fcntl is None:
        return
    try:
        fcntl.flock(fd, fcntl.LOCK_UN)
    finally:
        os.close(fd)


def atomic_write(file_path: str, content: str) -> None:
    directory = os.path.dirname(file_path) or "."
    fd, tmp_path = tempfile.mkstemp(prefix=".track-", suffix=".tmp", dir=directory)
    try:
        with os.fdopen(fd, "w", encoding="utf-8", newline="") as f:
            f.write(content)
            f.flush()
            os.fsync(f.fileno())
        try:
            mode = stat.S_IMODE(os.stat(file_path).st_mode)
            os.chmod(tmp_path, mode)
        except OSError:
            pass
        os.replace(tmp_path, file_path)
    except Exception:
        try:
            os.unlink(tmp_path)
        except OSError:
            pass
        raise


def normalize_path(path: str) -> str:
    return os.path.normpath(os.path.abspath(os.path.expanduser(path)))


def resolve_workspace_dir() -> str:
    env_root = os.environ.get("AI_WORKSPACE_ROOT", "").strip()
    if env_root:
        base = os.path.abspath(os.path.expanduser(env_root))
        return os.path.join(base, ".ai-workspace")
    base = os.path.abspath(os.path.expanduser(os.getcwd()))
    normalized = base.replace("\\", "/")
    index = normalized.find(f"{WORKSPACE_MARKER}/")
    if index == -1 and normalized.endswith(WORKSPACE_MARKER):
        index = len(normalized) - len(WORKSPACE_MARKER)
    if index != -1:
        root = normalized[:index] or "/"
        return os.path.join(root, ".ai-workspace")
    return os.path.join(base, ".ai-workspace")


def workspace_dir_for_task(task_path: str) -> str:
    normalized = normalize_path(task_path).replace("\\", "/")
    index = normalized.find(TASK_PATH_MARKER)
    if index != -1:
        root = normalized[:index] or "/"
        return os.path.join(root, ".ai-workspace")
    return resolve_workspace_dir()


def task_lock_name(task_path: str) -> str:
    normalized = normalize_path(task_path).replace("\\", "/")
    index = normalized.find(TASK_PATH_MARKER)
    if index != -1:
        segments = normalized[index + len(TASK_PATH_MARKER):].split("/")
        if len(segments) >= 2:
            sprint_id = segments[0]
            match = TASK_FILE_PATTERN.match(segments[-1])
            if SPRINT_DIR_PATTERN.match(sprint_id) and match:
                return f"{sprint_id}-{match.group(1)}.lock"
    digest = hashlib.sha256(normalized.encode("utf-8")).hexdigest()
    return f"task-{digest[:16]}.lock"


def lock_dir_for(workspace_dir: str) -> str:
    return os.path.join(workspace_dir, ".locks")


def ensure_lock_dir(workspace_dir: str) -> str:
    lock_dir = lock_dir_for(workspace_dir)
    os.makedirs(lock_dir, mode=0o755, exist_ok=True)
    return lock_dir


def state_path_for(workspace_dir: str) -> str:
    return os.path.join(workspace_dir, "time-tracking", "state.json")


def ensure_state_dir(workspace_dir: str) -> None:
    try:
        os.makedirs(os.path.join(workspace_dir, "time-tracking"), exist_ok=True)
    except OSError:
        pass


@contextmanager
def state_lock(workspace_dir: str):
    path = state_path_for(workspace_dir)
    ensure_state_dir(workspace_dir)
    fd = None
    if fcntl is not None:
        try:
            lock_dir = ensure_lock_dir(workspace_dir)
            fd = os.open(os.path.join(lock_dir, STATE_LOCK_NAME), os.O_CREAT | os.O_RDWR, 0o600)
            fcntl.flock(fd, fcntl.LOCK_EX)
        except OSError:
            if fd is not None:
                os.close(fd)
                fd = None
    try:
        yield path
    finally:
        if fd is not None:
            try:
                fcntl.flock(fd, fcntl.LOCK_UN)
            finally:
                os.close(fd)


def empty_state():
    return {"version": STATE_VERSION, "sessions": {}, "active_intervals": {}, "suspended_intervals": {}}


def load_state(path: str):
    try:
        with open(path, "r", encoding="utf-8") as f:
            data = json.load(f)
    except Exception:
        return empty_state()
    if not isinstance(data, dict):
        return empty_state()
    state = empty_state()
    sessions = data.get("sessions")
    if isinstance(sessions, dict):
        state["sessions"] = {str(k): v for k, v in sessions.items() if isinstance(v, dict)}
    active = data.get("active_intervals")
    if isinstance(active, dict):
        state["active_intervals"] = {str(k): v for k, v in active.items() if isinstance(v, dict)}
    suspended = data.get("suspended_intervals")
    if isinstance(suspended, dict):
        state["suspended_intervals"] = {str(k): v for k, v in suspended.items() if isinstance(v, dict)}
    return state


def save_state(path: str, state) -> None:
    try:
        content = json.dumps(state, ensure_ascii=False, indent=2) + "\n"
        atomic_write(path, content)
    except Exception:
        return


def current_time():
    return datetime.now(timezone.utc).astimezone()


def to_aware(value):
    if value is None:
        return None
    if value.tzinfo is None:
        try:
            return value.astimezone()
        except Exception:
            return value.replace(tzinfo=timezone.utc)
    return value


def parse_time(value):
    return to_aware(parse_datetime(value))


def format_time(value) -> str:
    if value is None:
        return ""
    if value.tzinfo is not None:
        value = value.astimezone()
    return value.isoformat(timespec="seconds")


def idle_timeout():
    raw = os.environ.get("AI_TIME_TRACKING_IDLE_TIMEOUT_MIN", "").strip()
    try:
        minutes = float(raw)
    except (TypeError, ValueError):
        minutes = DEFAULT_IDLE_TIMEOUT_MIN
    if not math.isfinite(minutes) or minutes <= 0:
        minutes = DEFAULT_IDLE_TIMEOUT_MIN
    minutes = min(minutes, 525600.0)
    return timedelta(minutes=minutes)


def resolve_event_name(payload) -> str:
    argument = sys.argv[1].strip() if len(sys.argv) > 1 else ""
    name = argument or str(payload.get("hook_event_name") or "").strip()
    return name


def get_worktree(payload) -> str:
    value = str(payload.get("cwd") or "").strip()
    if not value:
        value = os.getcwd()
    return normalize_path(value)


def get_session_id(payload, worktree: str) -> str:
    value = str(payload.get("session_id") or "").strip()
    if not value:
        value = f"worktree:{worktree}"
    return value


def get_tool_name(payload) -> str:
    return str(payload.get("tool_name") or "").strip()


def is_task_file(path: str) -> bool:
    normalized = path.replace("\\", "/")
    return "/tasks/" in normalized and normalized.endswith(".md")


def read_task(path: str):
    try:
        with open(path, "r", encoding="utf-8") as f:
            content = f.read()
    except OSError:
        return None
    yaml_text, body = parse_frontmatter(content)
    if yaml_text is None:
        return None
    return {
        "yaml": yaml_text,
        "body": body,
        "status": extract_field(yaml_text, "status"),
        "role": extract_field(yaml_text, "role"),
        "active_agent": extract_field(yaml_text, "active_agent"),
        "has_active_agent": re.search(r"^active_agent\s*:", yaml_text, re.MULTILINE) is not None,
        "intervals": parse_intervals(yaml_text),
    }


def write_task(path: str, yaml_text: str, body: str, intervals, role: str, clear_active_agent: bool) -> None:
    duration_min = calc_total_minutes(intervals)
    intervals_count = len(intervals)
    by_agent = calc_by_agent(intervals, role or "unknown")
    intervals_block = format_intervals_yaml(intervals)
    by_agent_block = format_by_agent_yaml(by_agent)

    cleaned_yaml = yaml_text
    for key in ("work_intervals", "duration_min", "intervals_count", "by_agent"):
        cleaned_yaml = strip_field(cleaned_yaml, key)
    if clear_active_agent:
        cleaned_yaml = strip_field(cleaned_yaml, "active_agent")
    cleaned_yaml = cleaned_yaml.strip()

    new_yaml = (
        f"{cleaned_yaml}\n"
        f"{intervals_block}\n"
        f"duration_min: {duration_min}\n"
        f"intervals_count: {intervals_count}\n"
        f"{by_agent_block}"
    )

    atomic_write(path, f"---\n{new_yaml}\n---\n{body}")


def heartbeat(state, session_id: str, worktree: str, now_iso: str) -> bool:
    sessions = state["sessions"]
    active = state["active_intervals"]
    binding = sessions.get(session_id)
    task_path = ""
    if isinstance(binding, dict):
        task_path = str(binding.get("task_path") or "")
    if task_path:
        if task_path in active:
            active[task_path]["last_activity_at"] = now_iso
    else:
        candidates = [path for path, record in active.items() if record.get("worktree") == worktree]
        if len(candidates) == 1:
            task_path = candidates[0]
            active[task_path]["last_activity_at"] = now_iso
            active[task_path]["session_id"] = session_id
    if not task_path:
        return False
    sessions[session_id] = {
        "worktree": worktree,
        "task_path": task_path,
        "last_seen_at": now_iso,
    }
    return True


def in_scope(record, session_id: str, worktree: str, event_name: str) -> bool:
    record_session = str(record.get("session_id") or "")
    record_worktree = str(record.get("worktree") or "")
    if event_name == "SessionEnd":
        return bool(session_id) and record_session == session_id
    if session_id and record_session == session_id:
        return True
    return bool(worktree) and record_worktree == worktree


def find_task_files(workspace_dir: str):
    pattern = os.path.join(workspace_dir, "tasks", "**", "*.md")
    return sorted(glob.glob(pattern, recursive=True))


def peek_open_interval(path: str):
    task = read_task(path)
    if task is None or task["status"] != "in_progress":
        return None
    intervals = task["intervals"]
    if not intervals or "end" in intervals[-1]:
        return None
    start = intervals[-1].get("start") or ""
    if not start:
        return None
    agent = intervals[-1].get("agent") or task["active_agent"] or task["role"] or "unknown"
    return start, agent


def collect_actions(state, session_id: str, worktree: str, event_name: str, workspace_dir: str, exclude_path, full_scan: bool):
    actions = {}
    added = False
    for path, record in list(state["active_intervals"].items()):
        if exclude_path and path == exclude_path:
            continue
        if not in_scope(record, session_id, worktree, event_name):
            continue
        actions[path] = record
    if full_scan:
        for path in find_task_files(workspace_dir):
            normalized = normalize_path(path)
            if exclude_path and normalized == exclude_path:
                continue
            if normalized in state["active_intervals"]:
                continue
            found = peek_open_interval(normalized)
            if found is None:
                continue
            start, agent = found
            record = {
                "session_id": session_id,
                "worktree": worktree,
                "agent": agent,
                "interval_start": start,
                "last_activity_at": start,
            }
            state["active_intervals"][normalized] = record
            actions[normalized] = record
            added = True
    return actions, added


def close_interval(task_path: str, record, end_time) -> bool:
    lock_fd = None
    try:
        lock_fd = lock_task(task_path)
        task = read_task(task_path)
        if task is None:
            return False
        if task["status"] != "in_progress":
            return False
        intervals = task["intervals"]
        if not intervals or "end" in intervals[-1]:
            return False
        if intervals[-1].get("start") != record.get("interval_start"):
            return False
        intervals[-1]["end"] = format_time(end_time)
        write_task(task_path, task["yaml"], task["body"], intervals, task["role"], False)
        return True
    except Exception:
        return False
    finally:
        unlock_task(lock_fd)


def run_recovery(workspace_dir: str, session_id: str, worktree: str, event_name: str, now, timeout, exclude_path=None, full_scan=False, do_heartbeat=False) -> None:
    path = state_path_for(workspace_dir)
    ensure_state_dir(workspace_dir)
    planned = []
    with state_lock(workspace_dir):
        state = load_state(path)
        actions, added = collect_actions(state, session_id, worktree, event_name, workspace_dir, exclude_path, full_scan)
        for task_path, record in actions.items():
            if event_name == "SessionEnd":
                planned.append((task_path, record, now))
                continue
            baseline = parse_time(record.get("last_activity_at")) or parse_time(record.get("interval_start"))
            if baseline is None:
                continue
            if now - baseline > timeout:
                planned.append((task_path, record, baseline))
        changed = added
        if do_heartbeat:
            changed = heartbeat(state, session_id, worktree, format_time(now)) or changed
        if changed:
            save_state(path, state)

    removals = []
    closed = []
    for task_path, record, end_time in planned:
        if close_interval(task_path, record, end_time):
            closed.append((task_path, record, end_time))
        removals.append((task_path, record.get("interval_start")))

    if removals or event_name == "SessionEnd":
        with state_lock(workspace_dir):
            state = load_state(path)
            changed = False
            closed_paths = set()
            for task_path, interval_start in removals:
                record = state["active_intervals"].get(task_path)
                if record is not None and record.get("interval_start") == interval_start:
                    state["active_intervals"].pop(task_path, None)
                    changed = True
                    closed_paths.add(task_path)
            for task_path, record, end_time in closed:
                closed_paths.add(task_path)
                state["suspended_intervals"][task_path] = {
                    "session_id": str(record.get("session_id") or session_id),
                    "worktree": str(record.get("worktree") or worktree),
                    "agent": str(record.get("agent") or ""),
                    "closed_at": format_time(end_time),
                    "reason": "session_end" if event_name == "SessionEnd" else "idle",
                }
                changed = True
            for task_path in closed_paths:
                if task_path in state["active_intervals"]:
                    continue
                if event_name == "SessionEnd":
                    stale_sessions = [
                        sid for sid, binding in state["sessions"].items()
                        if isinstance(binding, dict) and binding.get("task_path") == task_path
                    ]
                else:
                    stale_sessions = [
                        sid for sid, binding in state["sessions"].items()
                        if isinstance(binding, dict) and binding.get("task_path") == task_path and sid != session_id
                    ]
                for sid in stale_sessions:
                    state["sessions"].pop(sid, None)
                    changed = True
            if event_name == "SessionEnd" and session_id and session_id in state["sessions"]:
                state["sessions"].pop(session_id, None)
                changed = True
            if changed:
                save_state(path, state)


def resume_interval(workspace_dir: str, session_id: str, worktree: str, now, timeout) -> None:
    path = state_path_for(workspace_dir)
    ensure_state_dir(workspace_dir)
    candidate = ""
    with state_lock(workspace_dir):
        state = load_state(path)
        active = state["active_intervals"]
        suspended = state["suspended_intervals"]
        binding = state["sessions"].get(session_id)
        if isinstance(binding, dict):
            candidate = str(binding.get("task_path") or "")
        if not candidate:
            by_session = [
                key for key, anchor in suspended.items()
                if str(anchor.get("session_id") or "") == session_id
            ]
            if len(by_session) == 1:
                candidate = by_session[0]
            else:
                by_worktree = [
                    key for key, anchor in suspended.items()
                    if str(anchor.get("worktree") or "") == worktree
                ]
                if len(by_worktree) == 1:
                    candidate = by_worktree[0]
        if not candidate or candidate in active:
            return

    now_iso = format_time(now)
    task_path = normalize_path(candidate)
    lock_fd = None
    operable = False
    agent = ""
    interval_start = ""
    try:
        lock_fd = lock_task(task_path)
        task = read_task(task_path)
        if task is None:
            return
        if task["status"] == "in_progress" and task["active_agent"]:
            operable = True
            agent = task["active_agent"]
            intervals = task["intervals"]
            if intervals and "end" not in intervals[-1]:
                interval_start = intervals[-1].get("start") or now_iso
            else:
                intervals.append({"start": now_iso, "agent": agent})
                write_task(task_path, task["yaml"], task["body"], intervals, task["role"], False)
                interval_start = now_iso
    except Exception:
        return
    finally:
        unlock_task(lock_fd)

    with state_lock(workspace_dir):
        state = load_state(path)
        changed = False
        if operable:
            state["active_intervals"][candidate] = {
                "session_id": session_id,
                "worktree": worktree,
                "agent": agent,
                "interval_start": interval_start,
                "last_activity_at": now_iso,
            }
            state["sessions"][session_id] = {
                "worktree": worktree,
                "task_path": candidate,
                "last_seen_at": now_iso,
            }
            changed = True
        else:
            if state["active_intervals"].pop(candidate, None) is not None:
                changed = True
            current = state["sessions"].get(session_id)
            if isinstance(current, dict) and current.get("task_path") == candidate:
                state["sessions"].pop(session_id, None)
                changed = True
        if state["suspended_intervals"].pop(candidate, None) is not None:
            changed = True
        if changed:
            save_state(path, state)


def process_task_file(task_path: str, workspace_dir: str, session_id: str, worktree: str, now, timeout) -> None:
    path = state_path_for(workspace_dir)
    record = None
    with state_lock(workspace_dir):
        state = load_state(path)
        stored = state["active_intervals"].get(task_path)
        if isinstance(stored, dict):
            record = dict(stored)

    now_iso = format_time(now)
    lock_fd = None
    parsed = False
    track = False
    active_agent = ""
    interval_start = ""
    try:
        lock_fd = lock_task(task_path)
        task = read_task(task_path)
        if task is None:
            return
        status = task["status"]
        if not status:
            return
        parsed = True
        role = task["role"]
        active_agent = task["active_agent"]
        active_agent_idle = task["has_active_agent"] and not active_agent
        fallback_agent = active_agent or role or "unknown"
        intervals = task["intervals"]
        changed = False
        clear_active_agent = False

        baseline = None
        if intervals and "end" not in intervals[-1]:
            if record is not None and record.get("interval_start") == intervals[-1].get("start"):
                baseline = parse_time(record.get("last_activity_at")) or parse_time(record.get("interval_start"))
            if baseline is None:
                baseline = parse_time(intervals[-1].get("start"))
        if baseline is not None and now - baseline > timeout:
            intervals[-1]["end"] = format_time(baseline)
            changed = True

        if status == "in_progress":
            if active_agent_idle:
                if intervals and "end" not in intervals[-1] and intervals[-1].get("agent"):
                    intervals[-1]["end"] = now_iso
                    changed = True
            elif not intervals or "end" in intervals[-1]:
                intervals.append({"start": now_iso, "agent": fallback_agent})
                changed = True
            else:
                current_agent = intervals[-1].get("agent") or role or "unknown"
                if active_agent and current_agent != active_agent:
                    intervals[-1]["end"] = now_iso
                    intervals.append({"start": now_iso, "agent": active_agent})
                    changed = True
        elif status in ("review", "blocked", "done"):
            if intervals and "end" not in intervals[-1]:
                intervals[-1]["end"] = now_iso
                changed = True
            if task["has_active_agent"]:
                clear_active_agent = True
                changed = True

        if changed:
            write_task(task_path, task["yaml"], task["body"], intervals, role, clear_active_agent)

        track = status == "in_progress" and bool(active_agent)
        if track:
            for item in reversed(intervals):
                if "end" not in item:
                    interval_start = item.get("start") or now_iso
                    break
            if not interval_start:
                interval_start = now_iso
    except Exception:
        return
    finally:
        unlock_task(lock_fd)

    if not parsed:
        return

    with state_lock(workspace_dir):
        state = load_state(path)
        changed = False
        if track:
            state["active_intervals"][task_path] = {
                "session_id": session_id,
                "worktree": worktree,
                "agent": active_agent,
                "interval_start": interval_start,
                "last_activity_at": now_iso,
            }
            state["sessions"][session_id] = {
                "worktree": worktree,
                "task_path": task_path,
                "last_seen_at": now_iso,
            }
            changed = True
        else:
            if state["active_intervals"].pop(task_path, None) is not None:
                changed = True
            binding = state["sessions"].get(session_id)
            if isinstance(binding, dict) and binding.get("task_path") == task_path:
                state["sessions"].pop(session_id, None)
                changed = True
        if state["suspended_intervals"].pop(task_path, None) is not None:
            changed = True
        if changed:
            save_state(path, state)


def handle_generic(payload, event_name: str, full_scan: bool) -> None:
    workspace_dir = resolve_workspace_dir()
    worktree = get_worktree(payload)
    session_id = get_session_id(payload, worktree)
    now = current_time()
    timeout = idle_timeout()
    do_heartbeat = event_name != "SessionEnd"
    run_recovery(workspace_dir, session_id, worktree, event_name, now, timeout, None, full_scan, do_heartbeat)
    if event_name in ("UserPromptSubmit", "PreToolUse", "PostToolUse"):
        resume_interval(workspace_dir, session_id, worktree, now, timeout)


def handle_task_edit(payload, file_path: str) -> None:
    task_path = normalize_path(file_path)
    workspace_dir = workspace_dir_for_task(task_path)
    worktree = get_worktree(payload)
    session_id = get_session_id(payload, worktree)
    now = current_time()
    timeout = idle_timeout()
    run_recovery(workspace_dir, session_id, worktree, "PostToolUse", now, timeout, task_path, False, False)
    process_task_file(task_path, workspace_dir, session_id, worktree, now, timeout)


def process_event(payload, event_name: str) -> None:
    if event_name == "PostToolUse" and get_tool_name(payload) in EDIT_TOOL_NAMES:
        tool_input = payload.get("tool_input")
        file_path = str(tool_input.get("file_path") or "") if isinstance(tool_input, dict) else ""
        if file_path and is_task_file(file_path) and os.path.isfile(file_path):
            handle_task_edit(payload, file_path)
            return
    if event_name in ("PreToolUse", "PostToolUse"):
        handle_generic(payload, event_name, False)
        return
    if event_name in ("UserPromptSubmit", "SessionStart"):
        handle_generic(payload, event_name, True)
        return
    if event_name in ("SessionEnd", "Stop"):
        handle_generic(payload, event_name, False)
        return


def main():
    try:
        raw = sys.stdin.read()
    except Exception:
        return
    try:
        payload = json.loads(raw) if raw.strip() else {}
    except Exception:
        payload = {}
    if not isinstance(payload, dict):
        payload = {}
    try:
        process_event(payload, resolve_event_name(payload))
    except Exception:
        return


if __name__ == "__main__":
    main()
