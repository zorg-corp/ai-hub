#!/usr/bin/env python3
import sys
import json
import os
import re
import stat
import tempfile
from datetime import datetime, timezone

try:
    import fcntl
except ImportError:
    fcntl = None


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
    lock_path = f"{file_path}.lock"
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


def main():
    try:
        payload = json.load(sys.stdin)
    except Exception:
        return

    file_path = payload.get("tool_input", {}).get("file_path", "")
    if not file_path or not os.path.isfile(file_path):
        return

    normalized = file_path.replace("\\", "/")
    if "/tasks/" not in normalized or not normalized.endswith(".md"):
        return

    lock_fd = None
    try:
        lock_fd = lock_task(file_path)

        with open(file_path, "r", encoding="utf-8") as f:
            content = f.read()

        yaml_text, body = parse_frontmatter(content)
        if yaml_text is None:
            return

        status = extract_field(yaml_text, "status")
        if not status:
            return

        role = extract_field(yaml_text, "role")
        active_agent = extract_field(yaml_text, "active_agent")
        has_active_agent_key = re.search(r"^active_agent\s*:", yaml_text, re.MULTILINE) is not None
        active_agent_idle = has_active_agent_key and not active_agent
        fallback_agent = active_agent or role or "unknown"

        intervals = parse_intervals(yaml_text)
        now_iso = datetime.now(timezone.utc).astimezone().isoformat(timespec="seconds")
        changed = False
        clear_active_agent = False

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
            if has_active_agent_key:
                clear_active_agent = True
                changed = True

        if not changed:
            return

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

        atomic_write(file_path, f"---\n{new_yaml}\n---\n{body}")
    except Exception:
        return
    finally:
        unlock_task(lock_fd)


if __name__ == "__main__":
    main()
