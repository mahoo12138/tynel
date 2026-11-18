import { listNew, listPush } from "@tynel/collections";

const xs = listNew<number>();
listPush(xs, "bad");
