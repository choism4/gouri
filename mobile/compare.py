"""Compare the observable partial order, allowing duplicate OS notifications."""
from pathlib import Path

expected = ["PASS hello/42 tall", "PASS hello/42 wide", "pause", "resume", "PASS hello/42"]
for name in ("probe", "baseline"):
    lines = Path(f"results/{name}.log").read_text().splitlines()
    print(name, lines)
    if name == "probe" and "callback-ok" not in lines:
        raise SystemExit("purego callback failed")
    events = iter(lines)
    for step in expected:
        if not any(line.startswith(step) for line in events):
            raise SystemExit(f"{name} missing {step} in sequence")
    if any(line in ("invalid", "FAIL") for line in lines):
        raise SystemExit(f"{name} invalid payload")
