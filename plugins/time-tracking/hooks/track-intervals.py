#!/usr/bin/env python3
import sys
import json
import os
import re
from datetime import datetime, timezone


def parse_frontmatter(text: str):
    match = re.match(r"^---\s*\n(.*?)\n---\s*\n(.*)$", text, re.DOTALL)
    if not match:
        return None, None
    return match.group(1), match.group(2)


def extract_field(yaml_text: str, key: str) -> str:
    m = re.search(rf"^{key}:\s*['\"]?([^'\"\n]+)['\"]?\s*$", yaml_text, re.MULTILINE)
    return m.group(1).strip() if m else ""


def parse_intervals(yaml_text: str):
    intervals = []
    block_match = re.search(
        r"^work_intervals:\s*\n((?:\s+-\s+.*\n?|\s+end:.*\n?)*)",
        yaml_text,
        re.MULTILINE,
    )
    if not block_match:
        return intervals

    current = {}
    for line in block_match.group(1).splitlines():
        s = line.strip()
        if s.startswith("- start:"):
            if current:
                intervals.append(current)
            val = s.split(":", 1)[1].strip().strip("\"'")
            current = {"start": val}
        elif s.startswith("end:") and current:
            val = s.split(":", 1)[1].strip().strip("\"'")
            current["end"] = val
    if current:
        intervals.append(current)
    return intervals


def calc_total_minutes(intervals) -> float:
    total_sec = 0.0
    for item in intervals:
        if "start" in item and "end" in item:
            try:
                t1 = datetime.fromisoformat(item["start"])
                t2 = datetime.fromisoformat(item["end"])
                diff = (t2 - t1).total_seconds()
                if diff > 0:
                    total_sec += diff
            except ValueError:
                continue
    return round(total_sec / 60.0, 2)


def format_intervals_yaml(intervals) -> str:
    if not intervals:
        return "work_intervals: []"
    lines = ["work_intervals:"]
    for item in intervals:
        lines.append(f"  - start: \"{item['start']}\"")
        if "end" in item:
            lines.append(f"    end: \"{item['end']}\"")
    return "\n".join(lines)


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

    with open(file_path, "r", encoding="utf-8") as f:
        content = f.read()

    yaml_text, body = parse_frontmatter(content)
    if yaml_text is None:
        return

    status = extract_field(yaml_text, "status")
    if not status:
        return

    intervals = parse_intervals(yaml_text)
    now_iso = datetime.now(timezone.utc).astimezone().isoformat(timespec="seconds")
    changed = False

    if status == "in_progress":
        if not intervals or "end" in intervals[-1]:
            intervals.append({"start": now_iso})
            changed = True
    elif status in ("review", "blocked", "done"):
        if intervals and "end" not in intervals[-1]:
            intervals[-1]["end"] = now_iso
            changed = True

    if not changed:
        return

    duration_min = calc_total_minutes(intervals)
    intervals_count = len(intervals)
    intervals_block = format_intervals_yaml(intervals)

    cleaned_yaml = re.sub(
        r"^work_intervals:\s*(?:\[\]|\n(?:\s+-\s+.*\n?|\s+end:.*\n?)*)",
        "",
        yaml_text,
        flags=re.MULTILINE,
    )
    cleaned_yaml = re.sub(r"^duration_min:.*\n?", "", cleaned_yaml, flags=re.MULTILINE)
    cleaned_yaml = re.sub(r"^intervals_count:.*\n?", "", cleaned_yaml, flags=re.MULTILINE)
    cleaned_yaml = cleaned_yaml.rstrip()

    new_yaml = (
        f"{cleaned_yaml}\n"
        f"{intervals_block}\n"
        f"duration_min: {duration_min}\n"
        f"intervals_count: {intervals_count}"
    )

    with open(file_path, "w", encoding="utf-8") as f:
        f.write(f"---\n{new_yaml}\n---\n{body}")


if __name__ == "__main__":
    main()
