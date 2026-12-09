function matches(re: RegExp, input: string): boolean {
  return re.test(input);
}

const basic = /^hello\s+\d+$/;
const ci = /abc/i;
const multi = /^line\d+$/m;
const dotall = /a.b/s;

console.log(basic.test("hello 42"));
console.log(basic.test("hello world"));
console.log(basic.source);
console.log(ci.test("AbC"));
console.log(multi.test("first\nline99\nlast"));
console.log(dotall.test("a\nb"));
console.log(matches(/foo-\d+/i, "FOO-7"));
console.log(matches(/foo-\d+/i, "bar-7"));
