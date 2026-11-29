"""Launch a local Sweep build, sample idle resource use, then stop this process.

Run on macOS: python3 scripts/measure-idle.py
Keep the window visible and avoid interaction during the measurement.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess
import time


def sample(pid):
    fields = subprocess.check_output(
        ["ps", "-p", str(pid), "-o", "rss=,time="], text=True
    ).split()
    seconds = 0.0
    for part in fields[1].split(":"):
        seconds = seconds * 60 + float(part)
    return {"rss_kib": int(fields[0]), "cpu_seconds": seconds}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--app", default="build/darwin-arm64/Sweep.app/Contents/MacOS/Sweep")
    parser.add_argument("--warmup", type=int, default=30)
    parser.add_argument("--seconds", type=int, default=60)
    args = parser.parse_args()
    if args.seconds < 1 or args.warmup < 0:
        parser.error("measurement duration must be positive and warmup nonnegative")
    output = Path("build/metrics")
    output.mkdir(parents=True, exist_ok=True)
    env = os.environ.copy()
    env["MYGO_FRAME_STATS"] = "all"
    with (output / "idle.log").open("w") as log:
        process = subprocess.Popen([str(Path(args.app).resolve())], stdout=log, stderr=log, env=env)
        try:
            time.sleep(args.warmup)
            if process.poll() is not None:
                raise RuntimeError("Sweep exited before sampling; close any existing instance and inspect build/metrics/idle.log")
            start = time.monotonic()
            first = sample(process.pid)
            samples = []
            for _ in range(args.seconds):
                time.sleep(1)
                samples.append(sample(process.pid))
            elapsed = time.monotonic() - start
            report = {
                "warmup_seconds": args.warmup,
                "idle_seconds": round(elapsed, 2),
                "idle_cpu_percent": round((samples[-1]["cpu_seconds"] - first["cpu_seconds"]) / elapsed * 100, 3),
                "mean_rss_mib": round(sum(s["rss_kib"] for s in samples) / len(samples) / 1024, 2),
                "peak_rss_mib": round(max(s["rss_kib"] for s in samples) / 1024, 2),
                "samples": samples,
            }
            (output / "idle.json").write_text(json.dumps(report, indent=2))
            print(json.dumps({k: v for k, v in report.items() if k != "samples"}, indent=2))
        finally:
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=5)


if __name__ == "__main__":
    main()
