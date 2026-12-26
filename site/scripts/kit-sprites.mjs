// Pixel drawings for Kit. Each row plays a two-second gesture once, then a six-second idle loop.
// Edit the tiles or the poses here, then run npm run sprites to regenerate public/kit.png.
import { PNG } from "pngjs";
import { writeFileSync } from "node:fs";

const poses = ["guide", "alert", "happy", "curious", "working", "wave"];
const cell = 40;
const frames = 96;
const sheet = new PNG({ width: cell * frames, height: cell * poses.length });
const palette = {
  "#": "111c38",
  d: "442639",
  s: "dd4224",
  o: "ff7523",
  a: "ff9b27",
  y: "ffca52",
  p: "ffa28a",
  t: "ff5773",
  w: "fff9e7",
  h: "f9c6a9",
  b: "0069b2",
  c: "55e5ff",
  l: "4c6ca0",
  n: "293f67",
  g: "203e6825",
};
const inks = Object.fromEntries(
  Object.entries(palette).map(([key, hex]) => [key, Buffer.from(hex.length === 6 ? hex + "ff" : hex, "hex")]),
);

const face = [
  ".....##############.....",
  "...##ooaaayyyyaaaao##...",
  "..#ooaaaaaaaaaaaaaaoo#..",
  "..#oaaaaaaaaaaaaaaaao#..",
  "..#oaawwwaaaaaawwwaao#..",
  ".#soaaaaaaaaaaaaaaaaoo#.",
  ".#ooaaaaaooooooaaaaaoo#.",
  "#soooaaooooooooooaaooos#",
  ".#wwwoooooooooooooowww#.",
  "#wwwwwwwoooooooowwwwwww#",
  "#hwwwwwwwwwwwwwwwwwwwwh#",
  ".##wppwwwwwwwwwwwwppw##.",
  "...#hwwwwwwwwwwwwwwh#...",
  "....##hhwwwwwwwwhh##....",
  "......############......",
];
const ears = [
  ["..##.....", ".#dd#....", ".#ddd#...", ".#dooo#..", ".#owpoo#.", ".#owppoo#", "#sowpppoo", "#sooooooo", "#sooooooo"],
  [".........", ".........", "###......", "#dd##....", "#ddoo##..", ".#owwoo#.", ".#owppoo#", ".#soppooo", "..#sooooo"],
  [".........", ".........", ".........", ".........", ".........", "..####...", "##ddoo###", "#ddowppoo", ".##sowppo"],
];
const tails = [
  [
    ".........####...",
    ".......##wwww#..",
    "......#wwwwww#..",
    ".....#wwwwwwww#.",
    "....#oowwwwwww#.",
    "...#oooowwowww#.",
    "..#oaaaoooooww#.",
    ".#oaaaaaooooow#.",
    ".#oaayaaaaoooo#.",
    "#soaaaaaaaooos#.",
    "#soooooooosss#..",
    "#ssooooossss#...",
    "..#sssssss##....",
    "...#######......",
  ],
  [
    "..........###...",
    ".........#www#..",
    "........#wwww#..",
    ".......#wwwwww#.",
    ".......#wwwwww#.",
    "......#owwwwww#.",
    "....##ooowwwww#.",
    "...#ooaaaoowow#.",
    "..#oaaayaaaaoo#.",
    ".#oaaaaaaaaooo#.",
    ".#oaaaaaaaaoos#.",
    "#soooooooaoos#..",
    "#soooooooooss#..",
    "#ssooooossss#...",
    "..#sssssss##....",
    "...#######......",
  ],
  [
    ".......####.....",
    "......#wwww##...",
    "......#wwwwww#..",
    "......#wwwwww#..",
    ".......#wwwwww#.",
    ".......#owwwww#.",
    ".......#oowoww#.",
    "......#ooaooow#.",
    ".....#ooaaaooo#.",
    "...##oaaayaaoo#.",
    "..#oaaaaaaaaoo#.",
    ".#oaaaaaaaaooo#.",
    ".#oaaaaaaaaoos#.",
    "#soooooooaoos#..",
    "#soooooooooss#..",
    "#ssooooossss#...",
    "..#sssssss##....",
    "...#######......",
  ],
];
const body = [
  "...############...",
  "..#soowwwwwwoos#..",
  ".#soowwwwwwwwoos#.",
  ".#soowwwwwwwwoos#.",
  "#ssooowwwwwwoooss#",
  "#sssooowwwwooosss#",
  "#ssssoohhhhoossss#",
  ".#dddssoooossddd#.",
  ".#ddddd####ddddd#.",
  ".#######..#######.",
];
const scarf = ["##############", "#bccccccccccb#", ".#bbbbbbbbbb#.", "..##########.."];
const paws = [
  ["..###.", ".#ooo#", ".#sso#", ".#ddd#", "..###."],
  ["..###.", ".#ddd#", "#oddd#", "#sso#.", ".###.."],
  [".###..", "#ddd#.", "#dpd#.", "#ddd#.", ".#oo#.", ".#so#.", "..#so#", "...##."],
];
const laptop = [
  "..###############",
  "..#lllllllllllll#",
  "..#lnnnnnnnnnnnl#",
  "..#nnnnnnnnnnnnn#",
  "..#nnncnnnnnnnnn#",
  "..#nnnncnnnnnnnn#",
  "..#nnncncccnnnnn#",
  "..#nnnnnnnnnnnnn#",
  "#################",
  "#llllllllllllll#.",
  ".##############..",
];

function paint(mood, frame, row) {
  function tile(lines, x, y, mirror = false) {
    lines.forEach((line, dy) => {
      for (let j = 0; j < line.length; ++j) {
        if (line[j] === ".") continue;
        const px = x + (mirror ? line.length - j - 1 : j),
          py = y + dy;
        if (px < 0 || px >= cell || py < 0 || py >= cell) throw Error("Tile outside frame: " + mood + frame);
        inks[line[j]].copy(sheet.data, 4 * ((row * cell + py) * sheet.width + frame * cell + px));
      }
    });
  }
  const between = (start, end) => frame >= start && frame <= end;
  const happy = mood === "happy",
    alert = mood === "alert",
    curious = mood === "curious";
  const working = mood === "working",
    wave = mood === "wave";
  const startled = alert && between(2, 15);
  const reach = mood === "guide" && (between(4, 16) || between(68, 75));
  const greeting = wave && frame < 23;
  const hop = happy ? ([0, 1, 2, 1, -2, -4, -5, -5, -4, -2, 0, 2, 1, 0, 0, -1, -2, -1, 0, 1][frame] ?? 0) : 0;
  const breath = frame % 24 > 13 ? 1 : 0;
  const lean = curious && (between(3, 15) || between(44, 52));
  const typing = working && (frame % 32 < 18 || frame > 85);
  const jump = Math.min(hop, 0) - (startled && frame < 6 ? 2 : 0);
  const nod = typing ? Math.floor(frame / 3) % 2 : breath;
  const x = (working ? 2 : 4) + (lean || reach ? 1 : 0);
  const y = 12 + (hop || jump || nod) - Number(startled);
  const tail = [0, 1, 2, 1, 0, 0, 1, 2, 2, 1, 0, 0][Math.floor(frame / (happy || wave ? 2 : 4)) % 12];
  tile(["..gggggggggggggggggggggggggg..", "gggggggggggggggggggggggggggggg"], 5, 36);
  tile(tails[tail], 23, 36 + jump - tails[tail].length);
  tile(body, 7, 27 + jump);
  tile(scarf, 9, y + 13);
  tile(face, x, y);
  const flick = between(26, 27) || frame === 30 || between(83, 84);
  const flat = (alert && !startled) || hop > 0;
  tile(ears[flat ? 2 : lean || flick || typing ? 1 : 0], x + 1, y - 6);
  tile(ears[flat ? 2 : frame === 49 || hop < -2 ? 1 : 0], x + 14, y - 6, true);
  const blink = between(35, 36) || between(76, 77) || frame === 80 || (happy && hop > 0);
  const grin = (happy && (frame < 23 || between(42, 60))) || (wave && frame < 15);
  const gaze = working || reach || lean || (alert && frame > 16) || between(52, 64) ? 1 : 0;
  const eye = blink
    ? ["....", "....", "....", "####"]
    : grin
      ? [".##.", "#..#", "#..#"]
      : startled
        ? [".##.", "#ww#", "####", "####", ".##."]
        : ["###", "#w#", "###", "###"];
  tile(eye, x + 5 + gaze, y + 6 + Number(lean || typing));
  tile(eye, x + 15 + gaze, y + 6 - Number(lean) + Number(typing));
  if (alert && !startled) {
    tile(["##..", "..##"], x + 5, y + 4, true);
    tile(["##..", "..##"], x + 15, y + 4);
  }
  const speaking = !working && !alert && !curious && (between(2, 4) || between(7, 9) || between(13, 16));
  const mouth = startled ? [".##.", "#tt#", ".##."] : grin || speaking ? ["####", ".tt."] : ["#..#", ".##."];
  tile([".##.", "####"], x + 10 + gaze, y + 9 - Number(startled));
  tile(mouth, x + 10 + gaze, y + 11 - Number(startled));
  const up = startled || hop < 0;
  tile(paws[up ? 1 : 0], up ? 5 : 8, up ? y + 11 : 28 + jump);
  if (greeting)
    tile(paws[2], 25 + Math.round(Math.sin(frame * 0.72) * 2), 21 + Math.round(Math.cos(frame * 0.72)), true);
  else tile(paws[up || reach ? 1 : 0], up ? 21 : reach ? 23 : 18, up ? y + 11 : reach ? y + 13 : 28 + jump, true);
  if (working) {
    tile(paws[0], 11, typing && frame % 4 < 2 ? 26 : 29);
    tile(laptop, 14, 26);
  }
}
poses.forEach((mood, row) => {
  for (let i = 0; i < frames; ++i) paint(mood, i, row);
});
writeFileSync(
  new URL("../public/kit.png", import.meta.url),
  PNG.sync.write(sheet, { filterType: 0, deflateLevel: 9, deflateStrategy: 0 }),
);
