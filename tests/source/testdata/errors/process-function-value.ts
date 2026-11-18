import { exit } from "@tynel/process";

const fn: (code: number) => void = exit;
fn(0);
