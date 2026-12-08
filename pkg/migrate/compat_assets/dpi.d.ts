export declare class LogicalSize {
  readonly type: 'Logical';
  width: number;
  height: number;
  constructor(width: number, height: number);
  constructor(object: { Logical: { width: number; height: number } });
  constructor(object: { width: number; height: number });
  toPhysical(scaleFactor: number): PhysicalSize;
  round(): LogicalSize;
  toJSON(): { width: number; height: number };
}

export declare class PhysicalSize {
  readonly type: 'Physical';
  width: number;
  height: number;
  constructor(width: number, height: number);
  constructor(object: { Physical: { width: number; height: number } });
  constructor(object: { width: number; height: number });
  toLogical(scaleFactor: number): LogicalSize;
  round(): PhysicalSize;
  toJSON(): { width: number; height: number };
}

export declare class LogicalPosition {
  readonly type: 'Logical';
  x: number;
  y: number;
  constructor(x: number, y: number);
  constructor(object: { Logical: { x: number; y: number } });
  constructor(object: { x: number; y: number });
  toPhysical(scaleFactor: number): PhysicalPosition;
  round(): LogicalPosition;
  toJSON(): { x: number; y: number };
}

export declare class PhysicalPosition {
  readonly type: 'Physical';
  x: number;
  y: number;
  constructor(x: number, y: number);
  constructor(object: { Physical: { x: number; y: number } });
  constructor(object: { x: number; y: number });
  toLogical(scaleFactor: number): LogicalPosition;
  round(): PhysicalPosition;
  toJSON(): { x: number; y: number };
}

export declare class Size {
  size: LogicalSize | PhysicalSize;
  constructor(size: LogicalSize | PhysicalSize);
  toLogical(scaleFactor: number): LogicalSize;
  toPhysical(scaleFactor: number): PhysicalSize;
  toJSON(): { [unit: string]: { width: number; height: number } };
}

export declare class Position {
  position: LogicalPosition | PhysicalPosition;
  constructor(position: LogicalPosition | PhysicalPosition);
  toLogical(scaleFactor: number): LogicalPosition;
  toPhysical(scaleFactor: number): PhysicalPosition;
  toJSON(): { [unit: string]: { x: number; y: number } };
}
