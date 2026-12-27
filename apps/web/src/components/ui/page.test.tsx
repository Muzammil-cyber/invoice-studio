import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { Dialog } from './page';

afterEach(cleanup);

beforeAll(() => {
  // jsdom has no <dialog> methods; close() fires "close" as browsers do.
  HTMLDialogElement.prototype.showModal = function (this: HTMLDialogElement) {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function (this: HTMLDialogElement) {
    this.open = false;
    this.dispatchEvent(new Event('close'));
  };
});

describe('Dialog', () => {
  it('has a close button that closes it', () => {
    const onClose = vi.fn();
    render(
      <Dialog open onClose={onClose} title="Design with AI">
        <p>Body</p>
      </Dialog>,
    );
    const dialog = screen.getByRole('dialog', { name: 'Design with AI', hidden: true });
    expect((dialog as HTMLDialogElement).open).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: 'Close dialog', hidden: true }));
    expect(onClose).toHaveBeenCalledOnce();
    expect((dialog as HTMLDialogElement).open).toBe(false);
  });

  it('stays open when a dialog inside it is closed', () => {
    const outer = vi.fn();
    const inner = vi.fn();
    render(
      <Dialog open onClose={outer} title="Outer">
        <Dialog open onClose={inner} title="Inner">
          <p>Body</p>
        </Dialog>
      </Dialog>,
    );
    const buttons = screen.getAllByRole('button', { name: 'Close dialog', hidden: true });
    fireEvent.click(buttons[1] as HTMLElement);
    expect(inner).toHaveBeenCalledOnce();
    expect(outer).not.toHaveBeenCalled();
  });
});
