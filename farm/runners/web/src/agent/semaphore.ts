export class BrowserSemaphore {
  private inUse = 0;

  constructor(private readonly maxConcurrent: number) {
    if (!Number.isInteger(maxConcurrent) || maxConcurrent < 1) {
      throw new Error(`maxConcurrent must be a positive integer, got ${maxConcurrent}`);
    }
  }

  get capacity(): number {
    return this.maxConcurrent;
  }

  get active(): number {
    return this.inUse;
  }

  get available(): number {
    return this.maxConcurrent - this.inUse;
  }

  tryAcquire(): boolean {
    if (this.inUse >= this.maxConcurrent) {
      return false;
    }
    this.inUse += 1;
    return true;
  }

  release(): void {
    if (this.inUse > 0) {
      this.inUse -= 1;
    }
  }
}
