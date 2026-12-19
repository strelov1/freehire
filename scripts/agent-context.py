#!/usr/bin/env python3
"""Collect bounded navigation context for a Go or web declaration."""

import argparse
import re
import shlex
import sys
from collections import defaultdict
from dataclasses import dataclass
from functools import cached_property
from pathlib import Path

TOKEN = re.compile(
    r'//[^\n]*|/\*.*?\*/|`[^`]*`|"(?:\\.|[^"\\])*"|'
    r"'(?:\\.|[^'\\])*'|[^\W\d]\w*|\d\w*|\n|[^\s]",
    re.DOTALL,
)
GENERATED = re.compile(r"^// Code generated .* DO NOT EDIT\.[ \t\r]*$", re.MULTILINE)
DECLARATIONS = {"func", "var", "const", "type"}
OPEN = {"(": ")", "[": "]", "{": "}"}


@dataclass
class Declaration:
    path: Path
    line: int
    names: tuple
    source: str
    tokens: list

    @cached_property
    def calls(self):
        # A func signature names the declaration, not a call: only scan its body.
        start = 0
        if self.tokens[:1] == ["func"] and "{" in self.tokens:
            start = self.tokens.index("{")
        return {
            token
            for index, token in enumerate(self.tokens[:-1])
            if index >= start
            and self.tokens[index + 1] == "("
            and (token.isidentifier() or token[:1] == "$")
        }

    def excerpt(self):
        return f"{self.path}:{self.line}\n{self.source}"


WEB_SUFFIXES = {".ts", ".js", ".svelte"}
SOURCE_SUFFIXES = {".go"} | WEB_SUFFIXES


def source_file(root, path):
    resolved = (root / path).resolve()
    if not resolved.is_relative_to(root):
        raise ValueError("path escapes the checkout")
    if resolved.suffix not in SOURCE_SUFFIXES:
        raise ValueError("expected a Go, TypeScript, JavaScript or Svelte source file")
    relative = resolved.relative_to(root)
    if relative.parts[:3] == ("internal", "api", "apigen"):
        raise ValueError(f"generated output: {relative}")
    if relative.as_posix().startswith(
        ("web/src/lib/generated/", "web/src/lib/docs/generated/")
    ):
        raise ValueError(f"generated output: {relative}")
    with resolved.open(encoding="utf-8", newline="") as stream:
        source = stream.read()
    header = source.split("\npackage ", 1)[0]
    if GENERATED.search(header):
        raise ValueError(f"generated output: {relative}")
    return relative, source


def declared_names(tokens):
    kind, *head = tokens
    if not head:
        return ()
    if kind == "func":
        if head[0] == "(":
            head = head[head.index(")") + 1 :]
        return tuple(head[:1])
    names = head[:1]
    for index in range(1, len(head) - 1, 2):
        if head[index] != ",":
            break
        names.append(head[index + 1])
    return tuple(names)


def scan(path, source):
    """Split top-level declarations using Go delimiters and statement endings."""
    stack = []
    parts = []
    declarations = []
    start = end = 0
    group = []
    names = []
    package = ""
    for match in TOKEN.finditer(source):
        token = match[0]
        if token.startswith(("//", "/*")):
            if "\n" not in token:
                continue
            token = "\n"
        if token == "\n" and (
            not parts or not re.fullmatch(r"[\w\])}\"'`]", parts[-1][-1:])
        ):
            continue
        if token in (";", "\n") and not stack:
            if parts[:1] == ["package"] and len(parts) > 1:
                package = parts[1]
            if parts and parts[0] in DECLARATIONS:
                declarations.append(
                    Declaration(
                        path,
                        source.count("\n", 0, start) + 1,
                        tuple(names)
                        if parts[1:2] == ["("] and parts[0] != "func"
                        else declared_names(parts),
                        source[start:end],
                        parts,
                    )
                )
            parts, names, group = [], [], []
            continue
        if token == "\n" and stack != [")"]:
            continue
        if not parts:
            start = match.start()
        if stack == [")"] and parts[:1] in (["var"], ["const"], ["type"]):
            if token in (";", "\n", ")"):
                if group:
                    names.extend(declared_names([parts[0], *group]))
                group = []
            else:
                group.append(token)
        if token in OPEN:
            stack.append(OPEN[token])
        elif stack and token == stack[-1]:
            stack.pop()
        if token != "\n":
            parts.append(token)
            end = match.end()
    return package, declarations


def parse_source(path, source):
    return scan(path, source + "\n")


WEB_DECLARATION = re.compile(
    r"^[ \t]*(?:export\s+)?(?:default\s+)?(?:declare\s+)?"
    r"((?:async\s+)?function|const|let|var|class|interface|type|enum)"
    r"\s*\*?\s*([A-Za-z_$][\w$]*)",
    re.MULTILINE,
)
WEB_TOKENS = re.compile(r"[A-Za-z_$][\w$]*|\(|\)")


def balanced_end(text, brace):
    """Index just past the brace matching text[brace], skipping strings."""
    depth = 0
    index = brace
    quote = None
    while index < len(text):
        char = text[index]
        if quote:
            if char == "\\":
                index += 1
            elif char == quote:
                quote = None
        elif text[index : index + 2] == "//":
            newline = text.find("\n", index)
            index = len(text) if newline == -1 else newline
            continue
        elif text[index : index + 2] == "/*":
            close = text.find("*/", index + 2)
            index = len(text) if close == -1 else close + 1
            continue
        elif char in ("'", '"', "`"):
            quote = char
        elif char == "{":
            depth += 1
        elif char == "}":
            depth -= 1
            if depth == 0:
                return index + 1
        index += 1
    return len(text)


def balanced_paren_end(text, opening):
    depth = 0
    for index in range(opening, len(text)):
        if text[index] == "(":
            depth += 1
        elif text[index] == ")":
            depth -= 1
            if depth == 0:
                return index + 1
    return len(text)


def function_end(text, start):
    """End of a function: its body is the brace block after the signature.

    An object return type contributes one extra block before the body.
    Anything after the body (a following test, a callback) is not ours.
    """
    opening = text.find("(", start)
    if opening == -1:
        return None
    brace = text.find("{", balanced_paren_end(text, opening))
    if brace == -1:
        return None
    end = balanced_end(text, brace)
    following = text.find("{", end)
    gap = text[end:following] if following != -1 else ""
    if following != -1 and not gap.strip(" \t\r\n;"):
        # `{...} {` with nothing between: the first block was the return type.
        end = balanced_end(text, following)
    return end


def web_block(text, start):
    """Return one declaration, including a function body after its signature."""
    brace = text.find("{", start)
    semi = text.find(";", start)
    if brace == -1 or (semi != -1 and semi < brace):
        end = semi + 1 if semi != -1 else text.find("\n", start)
        return text[start : end if end != -1 else len(text)]
    match = WEB_DECLARATION.match(text, start)
    if match and "function" in match.group(1):
        end = function_end(text, start)
        if end is not None:
            return text[start:end]
    end = balanced_end(text, brace)
    # A destructured parameter or object type can precede the value or body.
    ahead = text.find("{", end)
    stop = text.find(";", end)
    if (
        ahead != -1
        and (stop == -1 or ahead < stop)
        and ahead - end < 120
        and not WEB_DECLARATION.search(text, end, ahead)
    ):
        end = balanced_end(text, ahead)
    tail = text[end : end + 8].lstrip()
    if tail.startswith(";"):
        end += text[end:].find(";") + 1
    return text[start:end]


def scan_web(path, source):
    """Locate top-level web declarations; Svelte code lives in <script>."""
    text, offset = source, 1
    if path.suffix == ".svelte":
        match = re.search(r"<script[^>]*>(.*?)</script>", source, re.DOTALL)
        if not match:
            return []
        text = match.group(1)
        offset = source.count("\n", 0, match.start(1)) + 1
    declarations = []
    for match in WEB_DECLARATION.finditer(text):
        block = web_block(text, match.start())
        declarations.append(
            Declaration(
                path,
                offset + text.count("\n", 0, match.start()),
                (match.group(2),),
                block.strip(),
                WEB_TOKENS.findall(block),
            )
        )
    return declarations


def web_check(root, path):
    stem = path.stem.removeprefix("+")
    for suffix in (".test.ts", ".spec.ts"):
        test = path.with_name(stem + suffix)
        if (root / test).is_file():
            relative = test.as_posix()
            if relative.startswith("web/"):
                relative = relative[len("web/") :]
            return f"sh scripts/heavy.sh pnpm --dir web exec vitest run {shlex.quote(relative)}"
    return "sh scripts/heavy.sh pnpm --dir web run check"


def reading_paths(root, path):
    references = []
    for directory in (*reversed(path.parent.parents), path.parent):
        instructions = directory / "AGENTS.md"
        absolute = (root / instructions).resolve()
        if absolute.is_relative_to(root) and absolute.is_file():
            yield str(instructions)
            for link in re.findall(
                r"\]\(([^\s()]+\.md(?:#[^\s()]+)?)\)",
                absolute.read_text(encoding="utf-8"),
            ):
                target, fragment, section = link.partition("#")
                if Path(target).name.startswith("AGENT-REFERENCE"):
                    resolved = (root / directory / target).resolve()
                    if resolved.is_relative_to(root):
                        references.append(
                            f"{resolved.relative_to(root)}{fragment}{section}"
                        )
    yield from references


def caller_names(declarations, symbol):
    """Index calls once, including indirect entry points and recursion."""
    parents = defaultdict(set)
    for decl in declarations:
        for name in decl.calls:
            parents[name].update(decl.names)
    reachable = {symbol}
    pending = [symbol]
    while pending:
        unseen = parents[pending.pop()] - reachable
        pending.extend(unseen)
        reachable.update(unseen)
    return reachable


def context_web(root, path, symbol, source):
    local = scan_web(path, source)
    matches = [decl for decl in local if symbol in decl.names]
    if len(matches) != 1:
        problem = "ambiguous" if matches else "missing"
        raise ValueError(f"{problem} symbol {symbol!r} in {path}")
    target = matches[0]
    siblings = local.copy()
    test_files = []
    skipped = []
    for sibling in sorted((root / path.parent).iterdir()):
        if sibling == root / path or sibling.is_symlink() or not sibling.is_file():
            continue
        if sibling.suffix not in WEB_SUFFIXES:
            continue
        try:
            sibling_path, sibling_source = source_file(root, sibling.relative_to(root))
        except (ValueError, OSError) as error:
            skipped.append(str(error))
            continue
        if sibling.name.endswith((".test.ts", ".spec.ts", ".test.js", ".spec.js")):
            test_files.append((sibling_path, sibling_source))
        else:
            siblings.extend(scan_web(sibling_path, sibling_source))

    references = {t for t in target.tokens if t not in ("(", ")")} - {symbol}
    callers = [d for d in siblings if d is not target and symbol in d.calls]
    yield "Declaration", target.excerpt()
    yield "Package check", web_check(root, path)
    for reading in dict.fromkeys(reading_paths(root, path)):
        yield "Read", reading
    for decl in siblings:
        if set(decl.names) & references:
            yield "Referenced declaration (lexical match)", decl.excerpt()
    found_caller = False
    for decl in callers:
        found_caller = True
        yield "Same-package caller (lexical match)", decl.excerpt()
    # Component markup and top-level script statements call symbols outside
    # any declaration; fall back to a window around the raw call site.
    pattern = re.compile(rf"\b{re.escape(symbol)}\s*\(")
    caller_paths = {d.path for d in callers}
    for decl_path in sorted({d.path for d in siblings} - caller_paths - {path}):
        try:
            text = (root / decl_path).read_text(encoding="utf-8")
        except OSError:
            continue
        match = pattern.search(text)
        if match:
            found_caller = True
            line = text.count("\n", 0, match.start()) + 1
            lines = text.splitlines()
            window = "\n".join(lines[max(0, line - 6) : line + 5])
            yield "Same-package caller (lexical match)", f"{decl_path}:{line}\n{window}"
    if not found_caller:
        yield "Same-package callers", "No lexical calls found."

    reachable = caller_names(siblings, symbol)
    evidence = []
    for test_path, test_source in test_files:
        lines = test_source.splitlines()
        for number, line in enumerate(lines, 1):
            if any(re.search(rf"\b{re.escape(name)}\s*\(", line) for name in reachable):
                window = "\n".join(lines[max(0, number - 4) : number + 12])
                evidence.append(f"{test_path}:{number}\n{window}")
                break
    for item in evidence:
        yield "Test evidence (lexical match)", item
    if not evidence:
        yield "Test evidence", "No matching test declarations found."
    for item in skipped:
        yield "Skipped source", item


def context(root, path, symbol):
    path, source = source_file(root, path)
    if path.suffix != ".go":
        yield from context_web(root, path, symbol, source)
        return
    package, local = parse_source(path, source)
    matches = [decl for decl in local if symbol in decl.names]
    if len(matches) != 1:
        problem = "ambiguous" if matches else "missing"
        raise ValueError(f"{problem} symbol {symbol!r} in {path}")
    target = matches[0]
    siblings = local.copy()
    tests = []
    skipped = []
    for sibling in sorted((root / path.parent).glob("*.go")):
        if sibling == root / path or sibling.is_symlink():
            continue
        try:
            sibling_path, sibling_source = source_file(root, sibling)
        except (ValueError, OSError) as error:
            skipped.append(str(error))
            continue
        sibling_package, declarations = parse_source(sibling_path, sibling_source)
        if sibling.name.endswith("_test.go"):
            if sibling_package in (package, package + "_test"):
                tests.extend(declarations)
        elif sibling_package == package:
            siblings.extend(declarations)

    references = set(target.tokens) - {symbol}
    callers = [decl for decl in siblings if decl is not target and symbol in decl.calls]
    yield "Declaration", target.excerpt()
    yield (
        "Package check",
        f"sh scripts/heavy.sh go test {shlex.quote(f'./{path.parent}')}",
    )
    for reading in dict.fromkeys(reading_paths(root, path)):
        yield "Read", reading
    for decl in siblings:
        if set(decl.names) & references:
            yield "Referenced declaration (lexical match)", decl.excerpt()
    for decl in callers:
        yield "Same-package caller (lexical match)", decl.excerpt()
    if not callers:
        yield "Same-package callers", "No lexical calls found."

    # Follow callers back to entry points to locate tests of unexported helpers.
    reachable = caller_names(siblings, symbol)
    evidence = [
        test
        for test in tests
        if any(name.startswith("Test") for name in test.names)
        and not test.calls.isdisjoint(reachable)
    ]
    evidence.sort(
        key=lambda test: (
            symbol not in test.calls,
            test.path.name != f"{path.stem}_test.go",
            len(test.source),
        )
    )
    for test in evidence:
        yield "Test evidence (lexical match)", test.excerpt()
    if not evidence:
        yield "Test evidence", "No matching test declarations found."
    for item in skipped:
        yield "Skipped source", item


def bounded(items, limit):
    notice = b"Omitted sections due to byte budget.\n"
    output = bytearray()
    omitted = 0
    for label, body in items:
        section = f"{label}\n{body}\n\n".encode()
        if len(section) + len(output) + len(notice) <= limit:
            output.extend(section)
        else:
            omitted += 1
    if omitted:
        output.extend(notice if limit >= len(notice) else b"...\n")
    return output


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--file", required=True, type=Path)
    parser.add_argument("--symbol", required=True)
    parser.add_argument("--budget", required=True, type=int)
    args = parser.parse_args()
    if args.budget < 1:
        parser.error("--budget must be a positive integer")
    try:
        output = bounded(
            context(Path(__file__).resolve().parents[1], args.file, args.symbol),
            4 * args.budget,
        )
    except (ValueError, OSError) as error:
        parser.error(str(error))
    sys.stdout.buffer.write(output)


if __name__ == "__main__":
    main()
