import assert from "node:assert/strict";
import { test } from "node:test";

import {
  fileHref,
  fileOfHref,
  indentLists,
  markedAt,
  mentionedIn,
  plainAddresses,
  remarkTaskText,
  taskCodes,
} from "./task-text.ts";

test("codes are found once each, not inside other words", () => {
  assert.deepEqual(
    taskCodes("MOB-12, (API-3) MOB-12'de; xMOB-1 MOB-1x MOB-0 a/MOB-7 A-1"),
    ["MOB-12", "API-3"],
  );
  const many = Array.from({ length: 60 }, (_, i) => `MOB-${i + 1}`).join(" ");
  assert.equal(taskCodes(many).length, 50);
});

test("mentions count while their whole name is in the text", () => {
  const people = [
    { uuid: "1", name: "Ali T" },
    { uuid: "2", name: "Ali Tan" },
    { uuid: "3", name: "Şule Öz" },
  ];
  assert.deepEqual(mentionedIn("@Ali Tan bak", people), ["2"]);
  assert.deepEqual(mentionedIn("(@Şule Öz'e) ve @Ali T.", people), ["1", "3"]);
  assert.deepEqual(mentionedIn("@Ali Tanrı a@Ali T", people), []);
  assert.deepEqual(mentionedIn("@Ali T", []), []);
  assert.deepEqual(mentionedIn("@A.B", [{ uuid: "4", name: "A+B" }]), []);
});

test("the editor marks mentions and codes of its own project", () => {
  const at = markedAt(["Ali T"], "MOB");
  assert.deepEqual(at("bak @Ali T"), { start: 4, end: 10 });
  assert.deepEqual(at("MOB-12 bitti"), { start: 0, end: 6 });
  assert.equal(at("UTF-8 ve @Veli"), null);
  assert.equal(markedAt([])("MOB-12 @Veli"), null);
});

test("known codes and mentions become links, code and links stay", () => {
  const text = (value) => ({ type: "text", value });
  const tree = {
    type: "root",
    children: [
      {
        type: "paragraph",
        children: [
          text("@Ali T MOB-1 ve MOB-2"),
          { type: "inlineCode", value: "MOB-1" },
          { type: "link", url: "/x", children: [text("MOB-1")] },
        ],
      },
    ],
  };
  remarkTaskText({
    tasks: [{ uuid: "u1", code: "MOB-1", title: "Giriş" }],
    names: ["Ali T"],
    taskHref: (uuid) => `/work/tasks/${uuid}`,
  })()(tree);
  assert.deepEqual(tree.children[0].children, [
    { type: "link", url: "#mention", title: null, children: [text("@Ali T")] },
    text(" "),
    {
      type: "link",
      url: "/work/tasks/u1",
      title: "Giriş",
      children: [text("MOB-1")],
    },
    text(" ve MOB-2"),
    { type: "inlineCode", value: "MOB-1" },
    { type: "link", url: "/x", children: [text("MOB-1")] },
  ]);
});

test("line breaks of the writer are kept", () => {
  const tree = { children: [{ type: "text", value: "bir\niki" }] };
  remarkTaskText({ tasks: [], names: [], taskHref: String })()(tree);
  assert.deepEqual(tree.children, [
    { type: "text", value: "bir" },
    { type: "break" },
    { type: "text", value: "iki" },
  ]);
});

test("files are linked by id", () => {
  assert.equal(fileOfHref(fileHref("abc")), "abc");
  assert.equal(fileOfHref("/work"), null);
  assert.equal(fileOfHref(undefined), null);
});

test("nested lists get the indent the editor reads", () => {
  assert.equal(
    indentLists("- a\n  - b\n    - c\n  - d\n- e"),
    "- a\n    - b\n        - c\n    - d\n- e",
  );
  assert.equal(indentLists("1. a\n   - b"), "1. a\n    - b");
  for (const same of [
    "- a\n    - b\n        - c",
    "metin\n\n    - kod",
    "```\n- a\n  - b\n```",
    "- a\n\nmetin\n- b",
  ]) {
    assert.equal(indentLists(same), same);
  }
});

test("addresses are saved without escapes, other text keeps them", () => {
  assert.equal(
    plainAddresses("a\\_b https://x.co/a\\_b\\_c ve www.x.co/d\\_e"),
    "a\\_b https://x.co/a_b_c ve www.x.co/d_e",
  );
  const code = "```\nhttps://x.co/a\\_b\n```";
  assert.equal(plainAddresses(code), code);
});
