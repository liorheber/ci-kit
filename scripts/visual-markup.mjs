// Use ci-kit's largest measured regions, after threshold and anti-alias filtering.
// Keep the originals in the artifact. Only the review copies get overlays.
export function markChanges(image, regions) {
  const { width, height, data } = image;
  const ink = [225, 18, 83, 255];
  const white = [255, 255, 255, 255];
  // White keylines keep the same region visible on dark and light surfaces.
  const boxes = [];
  for (const region of regions) {
    const x0 = Math.max(0, region.x - 9);
    const x1 = Math.min(width - 1, region.x + region.width + 8);
    const y0 = Math.max(0, region.y - 9);
    const y1 = Math.min(height - 1, region.y + region.height + 8);
    if (boxes.some(b => x0 >= b.x0 - 3 && x1 <= b.x1 + 3 && y0 >= b.y0 - 3 && y1 <= b.y1 + 3)) continue;
    boxes.push({ x0, x1, y0, y1 });
    for (let d = 0; d < 6; d++) {
      const color = d === 0 || d === 5 ? white : ink;
      for (let x = x0 + d; x <= x1 - d; x++) {
        data.set(color, ((y0 + d) * width + x) * 4);
        data.set(color, ((y1 - d) * width + x) * 4);
      }
      for (let y = y0 + d; y <= y1 - d; y++) {
        data.set(color, (y * width + x0 + d) * 4);
        data.set(color, (y * width + x1 - d) * 4);
      }
    }
  }
}

// Copy the same rectangle from both annotated captures so reviewers can
// see movement. Clamp at the viewport edges without losing the outline.
export function detailCrop(image, region) {
  const width = Math.min(image.width, Math.max(144, region.width + 36));
  const height = Math.min(image.height, Math.max(76, region.height + 36));
  const x = Math.min(image.width - width, Math.max(0, Math.floor(region.x + (region.width - width) / 2)));
  const y = Math.min(image.height - height, Math.max(0, Math.floor(region.y + (region.height - height) / 2)));
  const data = Buffer.alloc(width * height * 4);
  for (let row = 0; row < height; row++) {
    const start = ((y + row) * image.width + x) * 4;
    image.data.copy(data, row * width * 4, start, start + width * 4);
  }
  return { width, height, data };
}

// Measure the original pixels before drawing the outline. Require a clear
// majority fill on both sides. Photos and complex regions get geometry only.
export function measureChange(before, after, { x, y, width, height }) {
  const count = width * height;
  if (count < 16 || count > 250000) return;
  const pixel = (image, col, row) => {
    const offset = 4 * ((y + row) * image.width + x + col);
    return image.data[offset + 3] === 255 ? image.data.readUIntBE(offset, 3) : -1;
  };
  const fill = image => {
    const colors = new Map();
    for (let row = 0; row < height; row++) {
      for (let col = 0; col < width; col++) {
        const rgb = pixel(image, col, row);
        const n = (colors.get(rgb) ?? 0) + 1;
        if (n > count * 0.6) return rgb;
        colors.set(rgb, n);
      }
    }
  };
  const from = fill(before), to = fill(after);
  if (!(from >= 0 && to >= 0) || from === to) return;
  // Compare the inset of the fill along all four corners. Require the
  // centers of the edges to stay filled to avoid mislabelling a translation.
  function inset(image, rgb) {
    if (width < 24 || height < 12 || width < height) return;
    const offsets = [];
    for (const row of [0, height - 1]) {
      for (const reverse of [false, true]) {
        const col = n => reverse ? width - 1 - n : n;
        if (pixel(image, col(1), Math.floor(height / 2)) !== rgb) return;
        let n = 0;
        while (n < width / 2 && pixel(image, col(n), row) !== rgb) n++;
        if (n >= width / 2) return;
        offsets.push(n);
      }
    }
    if (Math.max(...offsets) - Math.min(...offsets) <= 2) return Math.min(...offsets);
  }
  let white = 0;
  for (let row = 0; row < height; row++) {
    for (let col = 0; col < width; col++) {
      if (pixel(before, col, row) === to && pixel(after, col, row) === 0xffffff) white++;
    }
  }
  return { from, to, whiteDetails: to !== 0xffffff && white >= Math.max(12, count * 0.01),
    insetCorners: inset(after, to) - inset(before, from) >= 4 };
}
