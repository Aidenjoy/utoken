"""Compare an arbitrary field in two consistent database exports without printing its values."""
import argparse
import csv
import json
from pathlib import Path


def snapshot(path, key, field):
    """CSV column names and row keys must be unambiguous, including composite primary keys."""
    rows = {}
    with path.open(encoding="utf-8-sig", newline="") as stream:
        reader = csv.DictReader(stream, strict=True)
        columns = reader.fieldnames
        if not columns or len(set(columns)) != len(columns) or not set(key + [field]).issubset(columns):
            raise ValueError("缺少主键或目标列，或标题重复")
        for row in reader:
            if None in row or None in row.values():
                raise ValueError("CSV 每行必须与标题列数一致")
            pk = tuple(row[name] for name in key)
            if not all(pk) or pk in rows:
                raise ValueError("主键为空或重复，请检查快照范围和复合主键")
            rows[pk] = (reader.line_num, row[field])
    return rows


def compare(before, after, key, field):
    """Return source line numbers only. Never print raw identifiers or old/new field values."""
    left, right = snapshot(before, key, field), snapshot(after, key, field)
    result = {"added": 0, "changed": 0, "removed": 0, "unchanged": 0, "locations": []}
    for pk, (line, value) in left.items():
        if pk not in right:
            action, other = "removed", None
        else:
            other, current = right[pk]
            action = "unchanged" if value == current else "changed"
        result[action] += 1
        if action != "unchanged":
            result["locations"].append({"action": action, "before_line": line, "after_line": other})
    for pk, (line, _) in right.items():
        if pk not in left:
            result["added"] += 1
            result["locations"].append({"action": "added", "before_line": None, "after_line": line})
    return result


def check(tmp):
    """A reordered export with duplicate user IDs must compare by the full batch key."""
    a, b = tmp / "before.csv", tmp / "after.csv"
    header = "user,batch,amount\n"
    a.write_text(header + "user-a,1,1.00000000\nuser-a,2,3.00000000\nuser-b,2,0\n", encoding="utf-8")
    b.write_text(header + "user-a,2,3.00000000\nuser-a,1,0\nuser-b,3,4.00000000\n", encoding="utf-8")
    result = compare(a, b, ["user", "batch"], "amount")
    if result != {"added": 1, "changed": 1, "removed": 1, "unchanged": 1, "locations": [
        {"action": "changed", "before_line": 2, "after_line": 3},
        {"action": "removed", "before_line": 4, "after_line": None},
        {"action": "added", "before_line": None, "after_line": 4},
    ]}:
        raise RuntimeError("字段变更定位或脱敏不符合预期")
    try:
        compare(a, b, ["user"], "amount")
    except ValueError:
        return
    raise RuntimeError("未拒绝不唯一的主键")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="只读对比同表两个 CSV 快照，按主键跟踪指定列")
    parser.add_argument("before", type=Path)
    parser.add_argument("after", type=Path)
    parser.add_argument("--key", action="append", required=True, help="主键列，复合主键可重复指定")
    parser.add_argument("--field", required=True, help="待跟踪字段名")
    args = parser.parse_args()
    try:
        print(json.dumps(compare(args.before, args.after, args.key, args.field)))
    except (OSError, ValueError, csv.Error) as exc:
        parser.error(str(exc))
