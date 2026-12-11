#!/usr/bin/env python3
# Copyright (C) 2026 Marcel W. Wysocki
# SPDX-License-Identifier: MIT
"""Fail when the Python license rows in docs/DEPENDENCIES.md disagree.

Each pin's SPDX value is read from its installed dist-info METADATA, in
License-Expression, License, then OSI classifier order. A dist with no
recognizable SPDX value, or no row in the table, fails closed.

Usage: python3 scripts/check_python_licenses.py <site-packages-dir>
"""

from __future__ import annotations

import re
import sys
from pathlib import Path

CLASSIFIER_SPDX = {
    "License :: OSI Approved :: MIT License": "MIT",
    "License :: OSI Approved :: Mozilla Public License 2.0 (MPL 2.0)": "MPL-2.0",
    "License :: OSI Approved :: GNU Lesser General Public License v3 (LGPLv3)": (
        "LGPL-3.0-or-later"
    ),
    "License :: OSI Approved :: GNU General Public License v3 (GPLv3)": (
        "GPL-3.0-or-later"
    ),
}


def norm_dist(name: str) -> str:
    """Return the PEP 503 normalized distribution name.

    Args:
        name: The distribution name as written in METADATA or the table.

    Returns:
        The name lowercased with runs of -, _ and . collapsed to -.
    """
    return re.sub(r"[-_.]+", "-", name).lower()


def table_spdx() -> dict[str, str]:
    """Read the pin rows of docs/DEPENDENCIES.md.

    Returns:
        Mapping of normalized pin name to its tabled SPDX value.
    """
    table: dict[str, str] = {}
    for line in Path("docs/DEPENDENCIES.md").read_text(encoding="utf-8").splitlines():
        if not line.strip().startswith("|"):
            continue
        cells = [cell.strip() for cell in line.strip().strip("|").split("|")]
        # A pin row has at least a name cell and a license cell.
        if len(cells) < 2 or not cells[0]:  # ruff: ignore[magic-value-comparison]
            continue
        if not re.fullmatch(r"[A-Za-z0-9_.-]+", cells[0]):
            continue
        table[norm_dist(cells[0])] = cells[1]
    return table


def spdx_from_metadata(dist: str, text: str) -> str:
    """Extract one pin's SPDX value from its METADATA text.

    Args:
        dist: The distribution name, for error messages.
        text: The METADATA file contents.

    Returns:
        The SPDX value the metadata records.

    Raises:
        SystemExit: When the metadata names no recognizable license.
    """
    expr = re.search(r"^License-Expression:\s*(.+)$", text, re.MULTILINE)
    if expr is not None:
        return str(expr.group(1)).strip()
    lic = re.search(r"^License:\s*(.+)$", text, re.MULTILINE)
    if lic is not None:
        stripped = str(lic.group(1)).strip()
        if stripped.lower() not in {"unknown", "license not specified"}:
            return (
                stripped[: -len(" License")].strip()
                if stripped.endswith(" License")
                else stripped
            )
    classifiers = re.findall(r"^Classifier:\s*(License ::.+)$", text, re.MULTILINE)
    mapped = [
        CLASSIFIER_SPDX[classifier.strip()]
        for classifier in classifiers
        if classifier.strip() in CLASSIFIER_SPDX
    ]
    if mapped:
        return mapped[0]
    print(
        f"{dist}: installed metadata names no SPDX license "
        f"(classifiers: {classifiers}); record the grant in "
        "scripts/check_python_licenses.py CLASSIFIER_SPDX or "
        "docs/DEPENDENCIES.md before trusting the row",
        file=sys.stderr,
    )
    raise SystemExit(1)


def installed_spdx(site: Path) -> dict[str, str]:
    """Read every installed dist's SPDX value under site.

    Args:
        site: The scripts env's site-packages directory.

    Returns:
        Mapping of normalized distribution name to its SPDX value.
    """
    found: dict[str, str] = {}
    for meta in sorted(site.glob("*.dist-info/METADATA")):
        text = meta.read_text(encoding="utf-8", errors="replace")
        name_m = re.search(r"^Name:\s*(.+)$", text, re.MULTILINE)
        if not name_m:
            continue
        dist = name_m.group(1).strip()
        found[norm_dist(dist)] = spdx_from_metadata(dist, text)
    return found


def equivalent(table_value: str, installed: str) -> bool:
    """Return whether a tabled value matches the installed SPDX value.

    Args:
        table_value: The SPDX value docs/DEPENDENCIES.md records.
        installed: The SPDX value the installed metadata records.

    Returns:
        True when they name the same grant. pyte's classifier maps to the
        -or-later spelling its LICENSE carries, so that form matches the
        plain LGPL-3.0 spelling too.
    """
    if table_value == installed:
        return True
    return installed == "LGPL-3.0-or-later" and table_value in {
        "LGPL-3.0",
        "LGPL-3.0-or-later",
    }


def drift_problems(site: Path) -> list[str]:
    """List every installed dist whose table row disagrees.

    Args:
        site: The scripts env's site-packages directory.

    Returns:
        One problem string per drifting dist, empty when the table and
        the installed metadata agree.
    """
    table = table_spdx()
    problems = []
    for dist, spdx in sorted(installed_spdx(site).items()):
        row = table.get(dist)
        if row is None:
            problems.append(
                f"{dist}: installed ({spdx}) but docs/DEPENDENCIES.md "
                "names no row for it"
            )
        elif not equivalent(row, spdx):
            problems.append(f"{dist}: table says {row}, installed metadata says {spdx}")
    return problems


def main() -> int:
    """Check the table against the installed metadata.

    Returns:
        0 when every installed dist matches its row, 1 on drift or a
        missing site-packages directory, 2 on a usage error.
    """
    # argv is the program name plus the one site-packages argument.
    if len(sys.argv) != 2:  # ruff: ignore[magic-value-comparison]
        print("usage: check_python_licenses.py <site-packages-dir>", file=sys.stderr)
        return 2
    site = Path(sys.argv[1])
    if not site.is_dir():
        print(f"make scripts-check: {site} is not a directory", file=sys.stderr)
        return 1
    problems = drift_problems(site)
    if problems:
        for problem in problems:
            print(f"make scripts-check: {problem}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
