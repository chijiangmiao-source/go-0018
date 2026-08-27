import { mkdir, readFile, writeFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const output = resolve(here, "../internal/httpapi/web/dist");
await mkdir(output, { recursive: true });

const inputs = [
  ["index.html", "index.html"],
  ["src/app.ts", "app.js"],
  ["src/style.css", "style.css"]
];
for (const [source, target] of inputs) {
  const data = await readFile(resolve(here, source), "utf8");
  await writeFile(resolve(output, target), data.replaceAll("\r\n", "\n"), "utf8");
}
console.log("deterministic console build complete");

