import importlib.util
import json
import os
import re
import subprocess
import sys
import tempfile
import unittest
from datetime import datetime, timedelta, timezone
from pathlib import Path
from unittest import mock

PLUGIN_ROOT = Path(__file__).resolve().parents[1]
HOOK_PATH = PLUGIN_ROOT / "hooks" / "track-intervals.py"
CALC_STATS_PATH = PLUGIN_ROOT / "skills" / "sprint-stats" / "scripts" / "calc_stats.py"
REPO_ROOT = PLUGIN_ROOT.parents[1]
SPRINT = "sprint-02"
AGENT = "core-workflow:coder"
STATE_RELATIVE = ".ai-workspace/time-tracking/state.json"


def load_hook():
    spec = importlib.util.spec_from_file_location("time_tracking_track_intervals", HOOK_PATH)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


HOOK = load_hook()


def now_local():
    return datetime.now(timezone.utc).astimezone()


def iso_at(moment):
    return moment.isoformat(timespec="seconds")


def minutes_ago(minutes):
    return now_local() - timedelta(minutes=minutes)


class TrackIntervalsTestCase(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.worktree = self.root / "worktree"
        self.worktree.mkdir(parents=True)
        self.source = self.worktree / "app.py"
        self.source.write_text("print('ok')\n", encoding="utf-8")
        self.tasks_dir = self.root / ".ai-workspace" / "tasks" / SPRINT / "coder"
        self.tasks_dir.mkdir(parents=True)
        self.env = mock.patch.dict(
            os.environ,
            {
                "AI_WORKSPACE_ROOT": str(self.root),
                "AI_TIME_TRACKING_IDLE_TIMEOUT_MIN": "15",
            },
        )
        self.env.start()
        self.addCleanup(self.env.stop)

    def make_task(self, task_id, status="in_progress", active_agent=AGENT, role="coder", name=None, interval_start=None):
        path = self.tasks_dir / (name or f"{task_id}-task.md")
        if interval_start is None:
            intervals_block = ["work_intervals: []"]
        else:
            intervals_block = [
                "work_intervals:",
                f'  - start: "{interval_start}"',
                f'    agent: "{active_agent}"',
            ]
        lines = [
            "---",
            f'id: "{task_id}"',
            f'sprint: "{SPRINT}"',
            f'title: "Task {task_id}"',
            f'role: "{role}"',
            f'status: "{status}"',
            f'active_agent: "{active_agent}"',
            *intervals_block,
            "duration_min: 0.0",
            "intervals_count: 0",
            "by_agent: {}",
            "---",
            "## Body",
            "",
            "Text.",
            "",
        ]
        with open(path, "w", encoding="utf-8", newline="\n") as handle:
            handle.write("\n".join(lines))
        return path

    def send(self, event, session_id, cwd=None, tool_name=None, file_path=None):
        payload = {
            "session_id": session_id,
            "cwd": str(cwd if cwd is not None else self.worktree),
            "hook_event_name": event,
        }
        if tool_name is not None:
            payload["tool_name"] = tool_name
        if file_path is not None:
            payload["tool_input"] = {"file_path": str(file_path)}
        HOOK.process_event(payload, event)

    def send_edit(self, task_path, session_id, cwd=None):
        self.send("PostToolUse", session_id, cwd=cwd, tool_name="Edit", file_path=task_path)

    def state_file(self):
        return self.root / ".ai-workspace" / "time-tracking" / "state.json"

    def read_state(self):
        path = self.state_file()
        if not path.exists():
            return {"version": 1, "sessions": {}, "active_intervals": {}}
        with open(path, "r", encoding="utf-8") as handle:
            return json.load(handle)

    def write_state(self, state):
        path = self.state_file()
        path.parent.mkdir(parents=True, exist_ok=True)
        with open(path, "w", encoding="utf-8", newline="\n") as handle:
            json.dump(state, handle, ensure_ascii=False, indent=2)
            handle.write("\n")

    @staticmethod
    def state_key(task_path):
        return os.path.normpath(os.path.abspath(str(task_path)))

    def active_record(self, task_path):
        return self.read_state()["active_intervals"].get(self.state_key(task_path))

    def rewind(self, task_path, interval_start, last_activity_at):
        text = task_path.read_text(encoding="utf-8")
        pattern = re.compile(r'(?m)^(  - start: ")[^"]*(")$')
        updated, count = pattern.subn(lambda match: match.group(1) + interval_start + match.group(2), text, count=1)
        if count != 1:
            raise AssertionError("open interval start not found")
        with open(task_path, "w", encoding="utf-8", newline="\n") as handle:
            handle.write(updated)
        state = self.read_state()
        record = state["active_intervals"][self.state_key(task_path)]
        record["interval_start"] = interval_start
        record["last_activity_at"] = last_activity_at
        self.write_state(state)

    def read_header(self, task_path):
        text = task_path.read_text(encoding="utf-8")
        return HOOK.parse_frontmatter(text)[0]

    def rewind_open_interval(self, task_path, interval_start, last_activity_at):
        lines = task_path.read_text(encoding="utf-8").splitlines()
        indexes = [index for index, line in enumerate(lines) if line.startswith('  - start: "')]
        if not indexes:
            raise AssertionError("open interval start not found")
        lines[indexes[-1]] = f'  - start: "{interval_start}"'
        with open(task_path, "w", encoding="utf-8", newline="\n") as handle:
            handle.write("\n".join(lines) + "\n")
        state = self.read_state()
        record = state["active_intervals"][self.state_key(task_path)]
        record["interval_start"] = interval_start
        record["last_activity_at"] = last_activity_at
        self.write_state(state)

    def read_by_agent(self, task_path):
        result = {}
        for line in HOOK.get_block_lines(self.read_header(task_path), "by_agent"):
            match = re.match(r'^\s*"([^"]+)"\s*:\s*([0-9.]+)\s*$', line)
            if match:
                result[match.group(1)] = float(match.group(2))
        return result

    def read_intervals(self, task_path):
        return HOOK.parse_intervals(self.read_header(task_path))

    @staticmethod
    def interval_minutes(interval):
        start = datetime.fromisoformat(interval["start"])
        end = datetime.fromisoformat(interval["end"])
        return round((end - start).total_seconds() / 60.0, 2)

    def test_normal_cycle_keeps_single_interval(self):
        task = self.make_task("0001")
        self.send_edit(task, "session-a")
        self.assertIn(self.state_key(task), self.read_state()["active_intervals"])
        intervals = self.read_intervals(task)
        self.assertEqual(len(intervals), 1)
        self.assertNotIn("end", intervals[0])

        start = iso_at(minutes_ago(5))
        self.rewind(task, start, start)

        self.send("Stop", "session-a")
        intervals = self.read_intervals(task)
        self.assertEqual(len(intervals), 1)
        self.assertNotIn("end", intervals[0])
        self.assertIn(self.state_key(task), self.read_state()["active_intervals"])

        self.send("SessionEnd", "session-a")
        intervals = self.read_intervals(task)
        self.assertEqual(len(intervals), 1)
        self.assertIn("end", intervals[0])
        header = self.read_header(task)
        self.assertEqual(HOOK.extract_field(header, "intervals_count"), "1")
        duration = float(HOOK.extract_field(header, "duration_min"))
        self.assertAlmostEqual(duration, self.interval_minutes(intervals[0]), places=2)
        self.assertGreaterEqual(duration, 4.9)
        self.assertEqual(self.read_state()["active_intervals"], {})

    def test_crash_recovery_closes_by_last_activity(self):
        task = self.make_task("0001")
        self.send_edit(task, "session-a")
        base = now_local()
        start = iso_at(base - timedelta(minutes=35))
        stale = iso_at(base - timedelta(minutes=30))
        self.rewind(task, start, stale)

        legacy_start = iso_at(base - timedelta(minutes=40))
        legacy = self.make_task("0009", name="0009-legacy.md", interval_start=legacy_start)

        self.send("SessionStart", "session-b")

        intervals = self.read_intervals(task)
        self.assertEqual(len(intervals), 1)
        self.assertIn("end", intervals[0])
        self.assertEqual(datetime.fromisoformat(intervals[0]["end"]), datetime.fromisoformat(stale))
        header = self.read_header(task)
        self.assertEqual(float(HOOK.extract_field(header, "duration_min")), 5.0)
        self.assertNotIn(self.state_key(task), self.read_state()["active_intervals"])

        legacy_intervals = self.read_intervals(legacy)
        self.assertEqual(len(legacy_intervals), 1)
        self.assertEqual(datetime.fromisoformat(legacy_intervals[0]["end"]), datetime.fromisoformat(legacy_start))
        self.assertEqual(float(HOOK.extract_field(self.read_header(legacy), "duration_min")), 0.0)

    def test_idle_pause_closes_by_last_activity_and_reopens(self):
        task = self.make_task("0001")
        self.send_edit(task, "session-a")
        base = now_local()
        start = iso_at(base - timedelta(minutes=25))
        stale = iso_at(base - timedelta(minutes=20))
        self.rewind(task, start, stale)

        self.send("UserPromptSubmit", "session-a")

        intervals = self.read_intervals(task)
        self.assertEqual(len(intervals), 2)
        self.assertIn("end", intervals[0])
        self.assertEqual(datetime.fromisoformat(intervals[0]["end"]), datetime.fromisoformat(stale))
        self.assertNotIn("end", intervals[1])
        self.assertGreaterEqual(
            datetime.fromisoformat(intervals[1]["start"]),
            datetime.fromisoformat(intervals[0]["end"]),
        )
        header = self.read_header(task)
        self.assertEqual(HOOK.extract_field(header, "intervals_count"), "2")
        self.assertEqual(float(HOOK.extract_field(header, "duration_min")), 5.0)
        record = self.active_record(task)
        self.assertIsNotNone(record)
        self.assertEqual(record["session_id"], "session-a")
        self.assertEqual(self.read_state()["suspended_intervals"], {})

    def test_parallel_sessions_and_ambiguous_binding(self):
        worktree_a = self.root / "worktree-a"
        worktree_b = self.root / "worktree-b"
        worktree_a.mkdir()
        worktree_b.mkdir()
        task_a = self.make_task("0001", name="0001-task.md")
        task_b = self.make_task("0002", name="0002-task.md")
        self.send_edit(task_a, "session-a", cwd=worktree_a)
        self.send_edit(task_b, "session-b", cwd=worktree_b)

        base = now_local()
        stale_start = iso_at(base - timedelta(minutes=35))
        stale_last = iso_at(base - timedelta(minutes=30))
        self.rewind(task_a, stale_start, stale_last)
        fresh_before = self.active_record(task_b)["last_activity_at"]

        self.send("UserPromptSubmit", "session-a", cwd=worktree_a)

        intervals_a = self.read_intervals(task_a)
        self.assertEqual(len(intervals_a), 2)
        self.assertEqual(datetime.fromisoformat(intervals_a[0]["end"]), datetime.fromisoformat(stale_last))
        self.assertNotIn("end", intervals_a[1])
        record_a = self.active_record(task_a)
        self.assertIsNotNone(record_a)
        self.assertEqual(record_a["session_id"], "session-a")
        record_b = self.active_record(task_b)
        self.assertIsNotNone(record_b)
        self.assertEqual(record_b["last_activity_at"], fresh_before)
        self.assertEqual(record_b["session_id"], "session-b")
        self.assertNotIn("end", self.read_intervals(task_b)[0])

        self.send("PreToolUse", "session-c", cwd=worktree_b)
        binding = self.read_state()["sessions"].get("session-c")
        self.assertIsNotNone(binding)
        self.assertEqual(binding["task_path"], self.state_key(task_b))
        self.assertEqual(self.active_record(task_b)["session_id"], "session-c")

        task_c = self.make_task("0003", name="0003-task.md")
        self.send_edit(task_c, "session-d", cwd=worktree_b)
        before = self.read_state()
        self.send("PreToolUse", "session-e", cwd=worktree_b)
        after = self.read_state()
        self.assertNotIn("session-e", after["sessions"])
        for path in (task_b, task_c):
            key = self.state_key(path)
            self.assertEqual(after["active_intervals"][key]["last_activity_at"], before["active_intervals"][key]["last_activity_at"])
            self.assertNotIn("end", self.read_intervals(path)[0])

    def test_resume_after_idle_via_pre_tool_use_and_session_end(self):
        task = self.make_task("0001")
        self.send_edit(task, "session-a")
        base = now_local()
        first_start = base - timedelta(minutes=25)
        first_end = base - timedelta(minutes=20)
        self.rewind(task, iso_at(first_start), iso_at(first_end))

        self.send("PreToolUse", "session-a", tool_name="Read", file_path=self.source)

        intervals = self.read_intervals(task)
        self.assertEqual(len(intervals), 2)
        self.assertIn("end", intervals[0])
        self.assertEqual(datetime.fromisoformat(intervals[0]["end"]), datetime.fromisoformat(iso_at(first_end)))
        self.assertNotIn("end", intervals[1])
        self.assertIn(self.state_key(task), self.read_state()["active_intervals"])
        self.assertEqual(self.read_state()["suspended_intervals"], {})

        second_start = now_local() - timedelta(minutes=4)
        self.rewind_open_interval(task, iso_at(second_start), iso_at(second_start))

        self.send("SessionEnd", "session-a")

        intervals = self.read_intervals(task)
        self.assertEqual(len(intervals), 2)
        for interval in intervals:
            self.assertIn("end", interval)
        header = self.read_header(task)
        duration = float(HOOK.extract_field(header, "duration_min"))
        expected = round(
            self.interval_minutes(intervals[0]) + self.interval_minutes(intervals[1]),
            2,
        )
        self.assertAlmostEqual(duration, expected, places=2)
        self.assertGreaterEqual(duration, 8.9)
        self.assertEqual(HOOK.extract_field(header, "intervals_count"), "2")
        self.assertEqual(self.read_by_agent(task), {AGENT: duration})
        state = self.read_state()
        self.assertEqual(state["active_intervals"], {})
        self.assertEqual(state["suspended_intervals"][self.state_key(task)]["reason"], "session_end")

    def test_resume_via_post_tool_use_and_second_idle_timeout(self):
        task = self.make_task("0001")
        self.send_edit(task, "session-a")
        base = now_local()
        self.rewind(task, iso_at(base - timedelta(minutes=25)), iso_at(base - timedelta(minutes=20)))

        self.send("PostToolUse", "session-a", tool_name="Read", file_path=self.source)

        intervals = self.read_intervals(task)
        self.assertEqual(len(intervals), 2)
        self.assertNotIn("end", intervals[1])

        second_start = now_local() - timedelta(minutes=30)
        second_last = now_local() - timedelta(minutes=25)
        self.rewind_open_interval(task, iso_at(second_start), iso_at(second_last))

        self.send("Stop", "session-a")

        intervals = self.read_intervals(task)
        self.assertEqual(len(intervals), 2)
        for interval in intervals:
            self.assertIn("end", interval)
        self.assertEqual(datetime.fromisoformat(intervals[1]["end"]), datetime.fromisoformat(iso_at(second_last)))
        header = self.read_header(task)
        duration = float(HOOK.extract_field(header, "duration_min"))
        expected = round(
            self.interval_minutes(intervals[0]) + self.interval_minutes(intervals[1]),
            2,
        )
        self.assertAlmostEqual(duration, expected, places=2)
        self.assertGreaterEqual(duration, 9.9)
        self.assertEqual(HOOK.extract_field(header, "intervals_count"), "2")
        self.assertEqual(self.read_by_agent(task), {AGENT: duration})
        self.assertNotIn(self.state_key(task), self.read_state()["active_intervals"])

    def test_repeated_activity_after_resume_does_not_add_interval(self):
        task = self.make_task("0001")
        self.send_edit(task, "session-a")
        base = now_local()
        self.rewind(task, iso_at(base - timedelta(minutes=25)), iso_at(base - timedelta(minutes=20)))
        self.send("PreToolUse", "session-a", tool_name="Read", file_path=self.source)

        intervals_before = self.read_intervals(task)
        self.assertEqual(len(intervals_before), 2)
        record_before = self.active_record(task)
        self.assertIsNotNone(record_before)

        self.send("PreToolUse", "session-a", tool_name="Read", file_path=self.source)
        self.send("PostToolUse", "session-a", tool_name="Read", file_path=self.source)
        self.send("PreToolUse", "session-a", tool_name="Grep", file_path=self.source)

        intervals_after = self.read_intervals(task)
        self.assertEqual(intervals_after, intervals_before)
        self.assertNotIn("end", intervals_after[1])
        record_after = self.active_record(task)
        self.assertIsNotNone(record_after)
        self.assertEqual(record_after["interval_start"], record_before["interval_start"])
        self.assertGreaterEqual(
            datetime.fromisoformat(record_after["last_activity_at"]),
            datetime.fromisoformat(record_before["last_activity_at"]),
        )
        self.assertEqual(self.read_state()["suspended_intervals"], {})

    def test_stop_and_session_start_do_not_resume_and_ambiguity_skips(self):
        task_one = self.make_task("0001")
        self.send_edit(task_one, "session-a")
        base = now_local()
        self.rewind(task_one, iso_at(base - timedelta(minutes=25)), iso_at(base - timedelta(minutes=20)))

        self.send("Stop", "session-a")
        intervals = self.read_intervals(task_one)
        self.assertEqual(len(intervals), 1)
        self.assertIn("end", intervals[0])
        self.assertEqual(self.read_state()["active_intervals"], {})
        self.assertEqual(self.read_state()["suspended_intervals"][self.state_key(task_one)]["reason"], "idle")

        self.send("SessionStart", "session-b")
        self.assertEqual(self.read_intervals(task_one), intervals)
        self.assertEqual(self.read_state()["active_intervals"], {})
        self.assertNotIn("session-b", self.read_state()["sessions"])

        self.send("SessionEnd", "session-a")
        self.send("UserPromptSubmit", "session-new")
        resumed = self.read_intervals(task_one)
        self.assertEqual(len(resumed), 2)
        self.assertNotIn("end", resumed[1])
        self.assertEqual(self.active_record(task_one)["session_id"], "session-new")
        self.assertEqual(self.read_state()["suspended_intervals"], {})

        task_two = self.make_task("0002")
        self.send_edit(task_two, "session-c")
        self.rewind(task_two, iso_at(base - timedelta(minutes=25)), iso_at(base - timedelta(minutes=20)))
        self.send("SessionEnd", "session-c")
        self.assertEqual(len(self.read_intervals(task_two)), 1)
        self.assertIn("end", self.read_intervals(task_two)[0])
        self.send("SessionEnd", "session-new")
        self.assertEqual(self.read_state()["active_intervals"], {})
        self.assertEqual(len(self.read_state()["suspended_intervals"]), 2)

        before = self.read_state()
        intervals_one_before = self.read_intervals(task_one)
        intervals_two_before = self.read_intervals(task_two)
        self.send("UserPromptSubmit", "session-z")
        self.assertEqual(self.read_state(), before)
        self.assertEqual(self.read_intervals(task_one), intervals_one_before)
        self.assertEqual(self.read_intervals(task_two), intervals_two_before)
        self.assertEqual(len(self.read_intervals(task_one)), 2)
        self.assertEqual(len(self.read_intervals(task_two)), 1)

    def test_header_calc_stats_and_git_ignore(self):
        task_closed = self.make_task("0001")
        self.send_edit(task_closed, "session-a")
        base = now_local()
        start = iso_at(base - timedelta(minutes=35))
        stale = iso_at(base - timedelta(minutes=30))
        self.rewind(task_closed, start, stale)
        self.send("SessionStart", "session-b")

        task_open = self.make_task("0002")
        self.send_edit(task_open, "session-c")

        header = self.read_header(task_closed)
        keys = set(re.findall(r"(?m)^([A-Za-z_][A-Za-z0-9_]*):", header))
        self.assertEqual(
            keys,
            {
                "id",
                "sprint",
                "title",
                "role",
                "status",
                "active_agent",
                "work_intervals",
                "duration_min",
                "intervals_count",
                "by_agent",
            },
        )

        env = os.environ.copy()
        env["AI_WORKSPACE_ROOT"] = str(self.root)
        result = subprocess.run(
            [sys.executable, str(CALC_STATS_PATH), SPRINT],
            cwd=str(REPO_ROOT),
            env=env,
            capture_output=True,
            text=True,
            timeout=60,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        closed_rows = [line for line in result.stdout.splitlines() if "| `0001` |" in line]
        open_rows = [line for line in result.stdout.splitlines() if "| `0002` |" in line]
        self.assertEqual(len(closed_rows), 1)
        self.assertEqual(len(open_rows), 1)
        self.assertIn("5 мин", closed_rows[0])
        self.assertIn("—", open_rows[0])

        ignored = subprocess.run(
            ["git", "check-ignore", "--no-index", STATE_RELATIVE],
            cwd=str(REPO_ROOT),
            capture_output=True,
            text=True,
            timeout=30,
        )
        self.assertEqual(ignored.returncode, 0, ignored.stderr)
        self.assertIn(STATE_RELATIVE, ignored.stdout)


if __name__ == "__main__":
    unittest.main()
