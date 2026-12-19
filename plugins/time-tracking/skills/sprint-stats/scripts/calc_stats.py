#!/usr/bin/env python3
import sys
import os
import glob
import re
from collections import defaultdict

def resolve_workspace_root() -> str:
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

    role_stats = defaultdict(lambda: {"tasks": 0, "min": 0.0, "intervals": 0})
    total_min = 0.0
    total_intervals = 0

    for t in tasks:
        r = t["role"]
        role_stats[r]["tasks"] += 1
        role_stats[r]["min"] += t["duration_min"]
        role_stats[r]["intervals"] += t["intervals_count"]
        total_min += t["duration_min"]
        total_intervals += t["intervals_count"]

    print(f"### Статистика времени: `{sprint_name}`\n")
    print("| Роль | Задач | Интервалов | Время (мин) | Время (ч) |")
    print("| :--- | :---: | :---: | :---: | :---: |")
    for role, st in sorted(role_stats.items()):
        hours = round(st["min"] / 60.0, 2)
        print(f"| `{role}` | {st['tasks']} | {st['intervals']} | {round(st['min'], 1)} | {hours} |")
    print(f"| **Итого** | **{len(tasks)}** | **{total_intervals}** | **{round(total_min, 1)}** | **{round(total_min / 60.0, 2)}** |\n")

    print("#### Детализация по задачам")
    print("| ID | Роль | Статус | Интервалы | Мин | Название |")
    print("| :--- | :--- | :--- | :---: | :---: | :--- |")
    for t in tasks:
        print(f"| `{t['id']}` | `{t['role']}` | `{t['status']}` | {t['intervals_count']} | {t['duration_min']} | {t['title']} |")


if __name__ == "__main__":
    main()
