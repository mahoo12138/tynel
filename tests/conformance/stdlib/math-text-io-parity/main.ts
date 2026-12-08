import { hypot, pow, round } from "@tynel/math";
import { indexOf, join, trim } from "@tynel/text";
import { writeStdout, writeStdoutLine } from "@tynel/io";
import { assertApprox, assertEqualString } from "@tynel/test";

function run(): void {
  let n = 2;
  n **= 10;
  console.log(n);
  console.log(round(-2.5));
  console.log(hypot(3, 4));
  const cleaned = trim("  hello  ");
  console.log(cleaned);
  console.log(indexOf("banana", "na"));
  const joined = join(["x", "y"], "-");
  console.log(joined);
  assertApprox(pow(9, 0.5), 3, 1e-12);
  assertEqualString(cleaned, "hello");
  writeStdout("io:");
  writeStdoutLine("ok");
}

run();
