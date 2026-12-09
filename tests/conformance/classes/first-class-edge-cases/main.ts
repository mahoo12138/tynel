// 验证一等类与构造器边界语义：
// 1. 多层继承下的 new.target 精确指向最外层实际调用的构造器
// 2. 闭包捕获的 ClassExpression 每次求值产生独立运行时类身份
// 3. 通过一等构造器值读写静态字段与 static {} 初始化顺序

class Base {
  tag: string;
  constructor() {
    if (new.target === Base) {
      this.tag = "target:Base";
    } else if (new.target === Mid) {
      this.tag = "target:Mid";
    } else if (new.target === Leaf) {
      this.tag = "target:Leaf";
    } else {
      this.tag = "target:Other";
    }
  }
}

class Mid extends Base {
  constructor() {
    super();
  }
}

class Leaf extends Mid {
  constructor() {
    super();
  }
}

const b = new Base();
const m = new Mid();
const l = new Leaf();
console.log(b.tag);
console.log(m.tag);
console.log(l.tag);

// 静态字段与构造器值读写
class Counter {
  static count: number = 0;
  static {
    Counter.count = Counter.count + 10;
  }
  id: number;
  constructor() {
    Counter.count = Counter.count + 1;
    this.id = Counter.count;
  }
}

const CtorRef: typeof Counter = Counter;
const c1 = new CtorRef();
const c2 = new Counter();
console.log(`counter:${c1.id},${c2.id},${CtorRef.count}`);

// 闭包捕获的 ClassExpression：每次调用工厂应生成独立运行时类身份
function makeAdderClass(offset: number) {
  let localBias = offset;
  return class {
    static initBias: number = localBias;
    value: number;
    constructor(x: number) {
      this.value = x + localBias;
    }
  };
}

const Add10 = makeAdderClass(10);
const Add20 = makeAdderClass(20);
const a10 = new Add10(5);
const a20 = new Add20(5);

console.log(`dyn:${a10.value},${a20.value}`);
console.log(`sameCtor:${Add10 === Add20}`);
console.log(`inst10:${a10 instanceof Add10},${a10 instanceof Add20}`);
console.log(`inst20:${a20 instanceof Add10},${a20 instanceof Add20}`);
