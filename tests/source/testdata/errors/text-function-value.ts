import { trim } from "@tynel/text";

const fn: (s: string) => string = trim;
console.log(fn(" hi "));
