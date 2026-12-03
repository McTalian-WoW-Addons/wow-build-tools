// Records what the Node setup says about a corpus of commit messages, for the
// parity tests. Run from the repo root, after `npm ci`:
//
//   node internal/commitlint/testdata/generate.mjs <rev>
//
// The corpus is every message and header in the history of <rev>, plus the
// edge cases in edge_cases.json. It calls commitlint the way
// .github/scripts/release-validate.mjs does: load() for the rules, then lint()
// with only those rules, which leaves the parser and default ignores at
// commitlint's defaults.
import lint from "@commitlint/lint";
import load from "@commitlint/load";
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";

const rev = process.argv[2];
if (!rev) throw new Error("usage: generate.mjs <rev>");

const dir = new URL(".", import.meta.url);
const git = (...args) =>
  execFileSync("git", args, { encoding: "utf8", maxBuffer: 64 * 1024 * 1024 });

const history = git("log", "-z", "--format=%h%n%B", rev)
  .split("\0")
  .filter(Boolean)
  .flatMap((record) => {
    const newline = record.indexOf("\n");
    const hash = record.slice(0, newline);
    const message = record.slice(newline + 1);
    return [
      { name: `${hash} message`, message },
      { name: `${hash} header`, message: message.split("\n")[0] },
    ];
  });
const edges = JSON.parse(readFileSync(new URL("edge_cases.json", dir), "utf8"));

const { rules } = await load();

const names = (problems) => problems.map((p) => p.name).sort();
const cases = [];
for (const { name, message } of [...edges, ...history]) {
  try {
    const result = await lint(message, rules);
    cases.push({
      name,
      message,
      errors: names(result.errors),
      warnings: names(result.warnings),
    });
  } catch {
    // release-validate.mjs reports a throw as invalid.
    cases.push({ name, message, throws: true, errors: [], warnings: [] });
  }
}

writeFileSync(
  new URL("node_results.json", dir),
  JSON.stringify({ revision: git("rev-parse", rev).trim(), cases }, null, 2) +
    "\n",
);
console.log(
  `${cases.length} cases (${edges.length} edge, ${history.length} history)`,
);
