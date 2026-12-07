import { expect, test } from "bun:test";
import { ecommerceReviewColumns, ECOMMERCE_REVIEW_PRIMARY_COLUMNS } from "@/lib/canvas/canvas-storyboard-columns";

test("the ecommerce board starts with the four items a reviewer needs", () => {
    expect(ecommerceReviewColumns()).toEqual([
        "shotNumber", "durationSeconds", "timeBeats", "plotDescription", "performanceBlocking", "dialogue",
    ]);
    expect(ECOMMERCE_REVIEW_PRIMARY_COLUMNS.map(column => column.label)).toEqual([
        "原片 / 新片时间", "镜头与动作", "商品 / 人物 / 场景", "最终口播",
    ]);
    expect(ecommerceReviewColumns(["dialogue", "assets"], true)).toEqual(["dialogue", "assets"]);
});
