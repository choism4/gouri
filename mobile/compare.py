"""Compare ordered transitions, allowing a transient portrait during foregrounding."""
from pathlib import Path


def trace(name, lines):
    print(name, lines)
    if name == "probe" and "callback-ok" not in lines:
        raise ValueError("purego callback failed")
    events = []
    paused = False
    for line in lines:
        if line.startswith("---------") or line == "callback-ok":
            continue
        if line in ("pause", "resume"):
            events.append(line)
            paused = line == "pause"
        elif line in ("PASS hello/42 tall", "PASS hello/42 wide"):
            if not paused and (not events or events[-1] != line):
                events.append(line)
        else:
            raise ValueError(f"{name} unexpected {line}")
    # The disposable Android host logs the first resume, suppressed by tao.
    if name == "probe" and events[:1] == ["resume"]:
        events.pop(0)
    tall, wide = "PASS hello/42 tall", "PASS hello/42 wide"
    if events[-3:] == ["resume", tall, wide]:
        del events[-2]
    if events[:4] != [tall, wide, "pause", "resume"] or events[-1:] != [wide]:
        raise ValueError(f"{name} incomplete {events}")
    return events


def compare(probe, baseline):
    a, b = trace("probe", probe), trace("baseline", baseline)
    if a != b or len(a) != 5:
        raise ValueError(f"unexpected transitions {a} vs {b}")


if __name__ == "__main__":
    compare(*(Path(f"results/{name}.log").read_text().splitlines()
              for name in ("probe", "baseline")))
