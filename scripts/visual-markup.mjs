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
