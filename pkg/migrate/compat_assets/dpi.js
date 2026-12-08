// Port of @tauri-apps/api/dpi. Size and Position serialize to the
// `tauri::Size` / `tauri::Position` enum shape ({ Logical: {...} } or
// { Physical: {...} }) that window/webview commands expect.

// Match Rust's `f64::round()` behavior: halfway values round away from zero.
function roundToPixel(value) {
  return value < 0 ? -Math.round(-value) : Math.round(value);
}

function unpack(args, tag, a, b) {
  if (args.length === 1) {
    const obj = args[0];
    if (obj && typeof obj === 'object' && tag in obj) {
      return [obj[tag][a], obj[tag][b]];
    }
    return [obj[a], obj[b]];
  }
  return [args[0], args[1]];
}

export class LogicalSize {
  /**
   * @param {...any} args `(width, height)`, `{ width, height }` or `{ Logical: { width, height } }`
   */
  constructor(...args) {
    this.type = 'Logical';
    [this.width, this.height] = unpack(args, 'Logical', 'width', 'height');
  }
  toPhysical(scaleFactor) {
    return new PhysicalSize(this.width * scaleFactor, this.height * scaleFactor);
  }
  round() {
    return new LogicalSize(roundToPixel(this.width), roundToPixel(this.height));
  }
  toJSON() {
    return { width: this.width, height: this.height };
  }
}

export class PhysicalSize {
  /**
   * @param {...any} args `(width, height)`, `{ width, height }` or `{ Physical: { width, height } }`
   */
  constructor(...args) {
    this.type = 'Physical';
    [this.width, this.height] = unpack(args, 'Physical', 'width', 'height');
  }
  toLogical(scaleFactor) {
    return new LogicalSize(this.width / scaleFactor, this.height / scaleFactor);
  }
  round() {
    return new PhysicalSize(roundToPixel(this.width), roundToPixel(this.height));
  }
  toJSON() {
    return { width: this.width, height: this.height };
  }
}

export class Size {
  /** @param {LogicalSize | PhysicalSize} size */
  constructor(size) {
    this.size = size;
  }
  toLogical(scaleFactor) {
    return this.size instanceof LogicalSize ? this.size : this.size.toLogical(scaleFactor);
  }
  toPhysical(scaleFactor) {
    return this.size instanceof PhysicalSize ? this.size : this.size.toPhysical(scaleFactor);
  }
  toJSON() {
    return { [`${this.size.type}`]: { width: this.size.width, height: this.size.height } };
  }
}

export class LogicalPosition {
  /**
   * @param {...any} args `(x, y)`, `{ x, y }` or `{ Logical: { x, y } }`
   */
  constructor(...args) {
    this.type = 'Logical';
    [this.x, this.y] = unpack(args, 'Logical', 'x', 'y');
  }
  toPhysical(scaleFactor) {
    return new PhysicalPosition(this.x * scaleFactor, this.y * scaleFactor);
  }
  round() {
    return new LogicalPosition(roundToPixel(this.x), roundToPixel(this.y));
  }
  toJSON() {
    return { x: this.x, y: this.y };
  }
}

export class PhysicalPosition {
  /**
   * @param {...any} args `(x, y)`, `{ x, y }` or `{ Physical: { x, y } }`
   */
  constructor(...args) {
    this.type = 'Physical';
    [this.x, this.y] = unpack(args, 'Physical', 'x', 'y');
  }
  toLogical(scaleFactor) {
    return new LogicalPosition(this.x / scaleFactor, this.y / scaleFactor);
  }
  round() {
    return new PhysicalPosition(roundToPixel(this.x), roundToPixel(this.y));
  }
  toJSON() {
    return { x: this.x, y: this.y };
  }
}

export class Position {
  /** @param {LogicalPosition | PhysicalPosition} position */
  constructor(position) {
    this.position = position;
  }
  toLogical(scaleFactor) {
    return this.position instanceof LogicalPosition ? this.position : this.position.toLogical(scaleFactor);
  }
  toPhysical(scaleFactor) {
    return this.position instanceof PhysicalPosition ? this.position : this.position.toPhysical(scaleFactor);
  }
  toJSON() {
    return { [`${this.position.type}`]: { x: this.position.x, y: this.position.y } };
  }
}
