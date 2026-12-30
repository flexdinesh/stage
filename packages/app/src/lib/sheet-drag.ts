type Point = { identifier: number; clientX: number; clientY: number };

/** How far a sheet must be dragged to close, whatever its height. */
const CLOSE_PX = 120;
/** A shorter drag still closes when it ends this fast (px per ms). */
const FLICK = 0.5;

/** One touch dragging a bottom sheet down. A cancelled drag cannot restart until a new touch starts. */
export class SheetDrag {
  /** How far down the sheet sits now; 0 until the drag owns the touch. */
  offset = 0;
  private origin: Point | null = null;
  private last: { y: number; at: number } | null = null;
  private speed = 0;

  start(point: Point, at: number): void {
    this.cancel();
    this.origin = point;
    this.last = { y: point.clientY, at };
  }

  /** True only while this drag owns a downward move. */
  move(point: Point, at: number): boolean {
    const { origin, last } = this;
    if (origin === null || last === null) return false;
    if (point.identifier !== origin.identifier) {
      this.cancel();
      return false;
    }
    const dx = Math.abs(point.clientX - origin.clientX);
    const dy = point.clientY - origin.clientY;
    if (this.offset === 0) {
      // Claim a downward move early, before the browser commits to native scrolling.
      if (Math.max(dx, Math.abs(dy)) < 8) return dy > dx;
      if (dy <= 0 || dx >= dy) {
        this.cancel();
        return false;
      }
    }
    if (at > last.at) this.speed = (point.clientY - last.y) / (at - last.at);
    this.last = { y: point.clientY, at };
    // Past the claim the sheet follows the finger both ways, never above its place.
    this.offset = Math.max(0, dy);
    return true;
  }

  /** Ends the touch; true when the sheet should close. */
  release(): boolean {
    const close = this.offset >= CLOSE_PX || (this.offset > 0 && this.speed >= FLICK);
    this.cancel();
    return close;
  }

  cancel(): void {
    this.origin = null;
    this.last = null;
    this.speed = 0;
    this.offset = 0;
  }
}
