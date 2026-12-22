#!/usr/bin/env python3
import sys
import os
import glob
import re
from collections import defaultdict
from datetime import datetime


def resolve_workspace_root() -> str:
    env_root = os.environ.get("AI_WORKSPACE_ROOT", "").strip()
    if env_root:
        return os.path.join(os.path.abspath(os.path.expanduser(env_root)), ".ai-workspace")

    script_dir = os.path.dirname(os.path.abspath(__file__))
    candidates = [
        ".claude/rules/workspace-paths.md",
        os.path.abspath(os.path.join(script_dir, "..", "..", "core-workflow", "skills", "workspace-paths", "SKILL.md")),
    ]
    for path in candidates:
        if os.path.isfile(path):
            with open(path, "r", encoding="utf-8") as f:
                m = re.search(r"`([^`\s]+)/tasks/<sprint-id>", f.read())
                if m:
                    return m.group(1)
    return ".ai-workspace"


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


def parse_by_agent(yaml_text: str):
    result = {}
    for line in get_block_lines(yaml_text, "by_agent"):
        s = line.strip()
        m = re.match(r"^['\"]?(.+?)['\"]?\s*:\s*([0-9]+(?:\.[0-9]+)?)\s*$", s)
        if m:
            agent = m.group(1).strip().strip("'\"")
            result[agent] = float(m.group(2))
    return result


def parse_task(path: str):
    with open(path, "r", encoding="utf-8") as f:
        content = f.read()
    m = re.match(r"^---\s*\n(.*?)\n---", content, re.DOTALL)
    if not m:
        return None
    yaml_text = m.group(1)

    def get_val(key, default=""):
        match = re.search(rf"^{key}:\s*['\"]?([^'\"\n]+)['\"]?\s*$", yaml_text, re.MULTILINE)
        return match.group(1).strip() if match else default

    return {
        "id": get_val("id", os.path.basename(path)[:4]),
        "title": get_val("title", os.path.basename(path)),
        "role": get_val("role", "unknown"),
        "status": get_val("status", "unknown"),
        "duration_min": float(get_val("duration_min", "0") or 0),
        "intervals_count": int(float(get_val("intervals_count", "0") or 0)),
        "by_agent": parse_by_agent(yaml_text),
        "intervals": parse_intervals(yaml_text),
    }


def find_task_files(sprint_arg: str):
    base_ws = resolve_workspace_root()
    if sprint_arg:
        active_dir = os.path.join(base_ws, "tasks", sprint_arg)
        if os.path.isdir(active_dir):
            return sprint_arg, glob.glob(os.path.join(active_dir, "**", "*.md"), recursive=True)
        archive_matches = glob.glob(os.path.join(base_ws, "archive", f"*_{sprint_arg}", "tasks"))
        if archive_matches:
            return sprint_arg, glob.glob(os.path.join(archive_matches[0], "**", "*.md"), recursive=True)
        return sprint_arg, []

    active_root = os.path.join(base_ws, "tasks")
    if os.path.isdir(active_root):
        sprints = sorted(os.listdir(active_root))
        if sprints:
            target = sprints[-1]
            return target, glob.glob(os.path.join(active_root, target, "**", "*.md"), recursive=True)
    return "unknown", []


def interval_minutes(item) -> float:
    if "start" not in item or "end" not in item:
        return 0.0
    try:
        t1 = datetime.fromisoformat(item["start"])
        t2 = datetime.fromisoformat(item["end"])
        diff = (t2 - t1).total_seconds()
    except (ValueError, TypeError):
        return 0.0
    return diff / 60.0 if diff > 0 else 0.0


def task_agent_breakdown(task):
    if task["by_agent"]:
        return {agent: round(minutes, 2) for agent, minutes in task["by_agent"].items()}
    totals = {}
    for item in task["intervals"]:
        agent = item.get("agent") or task["role"]
        minutes = interval_minutes(item)
        if minutes > 0:
            totals[agent] = totals.get(agent, 0.0) + minutes
    if totals:
        return {agent: round(minutes, 2) for agent, minutes in totals.items()}
    if task["duration_min"] > 0:
        return {task["role"]: round(task["duration_min"], 2)}
    return {}


def task_agent_intervals(task):
    counts = {}
    for item in task["intervals"]:
        agent = item.get("agent") or task["role"]
        counts[agent] = counts.get(agent, 0) + 1
    if counts:
        return counts
    if task["by_agent"]:
        return {}
    if task["intervals_count"] > 0:
        return {task["role"]: task["intervals_count"]}
    return {}


def format_minutes(value) -> str:
    return f"{round(value, 2):g}"


def format_short_agent(agent: str) -> str:
    return agent.rsplit(":", 1)[-1]


def format_task_time(task, breakdown) -> str:
    if task["duration_min"] > 0:
        base = f"{format_minutes(task['duration_min'])} мин"
    elif breakdown:
        base = f"{format_minutes(sum(breakdown.values()))} мин"
    else:
        return "—"
    if breakdown:
        parts = [
            f"{format_short_agent(agent)}: {format_minutes(minutes)}"
            for agent, minutes in sorted(breakdown.items())
        ]
        base += f" ({', '.join(parts)})"
    return base


def main():
    sprint_arg = sys.argv[1] if len(sys.argv) > 1 else ""
    sprint_name, files = find_task_files(sprint_arg)

    if not files:
        print(f"Задачи для спринта '{sprint_name}' не найдены.")
        return

    tasks = []
    for f in sorted(files):
        parsed = parse_task(f)
        if parsed:
            tasks.append(parsed)

    agent_stats = defaultdict(lambda: {"tasks": 0, "min": 0.0, "intervals": 0})
    total_min = 0.0
    total_intervals = 0

    for task in tasks:
        breakdown = task_agent_breakdown(task)
        counts = task_agent_intervals(task)
        for agent in set(breakdown) | set(counts):
            agent_stats[agent]["tasks"] += 1
            agent_stats[agent]["min"] += breakdown.get(agent, 0.0)
            agent_stats[agent]["intervals"] += counts.get(agent, 0)
        total_min += task["duration_min"] if task["duration_min"] > 0 else sum(breakdown.values())
        total_intervals += (
            task["intervals_count"] if task["intervals_count"] > 0 else sum(counts.values())
        )

    print(f"### Статистика времени: `{sprint_name}`\n")

    print("#### Сводка по агентам")
    print("| Агент | Задач | Интервалов | Время (мин) | Время (ч) |")
    print("| :--- | :---: | :---: | :---: | :---: |")
    for agent, st in sorted(agent_stats.items()):
        hours = round(st["min"] / 60.0, 2)
        print(f"| `{agent}` | {st['tasks']} | {st['intervals']} | {round(st['min'], 1)} | {hours} |")
    print(f"| **Итого** | **{len(tasks)}** | **{total_intervals}** | **{round(total_min, 1)}** | **{round(total_min / 60.0, 2)}** |\n")

    print("#### Детализация по задачам")
    print("| ID | Роль | Статус | Интервалы | Время | Название |")
    print("| :--- | :--- | :--- | :---: | :--- | :--- |")
    for task in tasks:
        breakdown = task_agent_breakdown(task)
        counts = task_agent_intervals(task)
        intervals_value = task["intervals_count"] if task["intervals_count"] > 0 else sum(counts.values())
        time_text = format_task_time(task, breakdown)
        print(
            f"| `{task['id']}` | `{task['role']}` | `{task['status']}` | "
            f"{intervals_value} | {time_text} | {task['title']} |"
        )


if __name__ == "__main__":
    main()
