import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

afterEach(cleanup);

import { MenuItem, Popover } from './popover';

describe('Popover', () => {
  it('opens a menu, runs an item and closes', () => {
    const run = vi.fn();
    render(
      <Popover label="More actions" kind="menu" trigger="More">
        {(close) => (
          <MenuItem
            onClick={() => {
              close();
              run();
            }}
          >
            Export
          </MenuItem>
        )}
      </Popover>,
    );
    const button = screen.getByRole('button', { name: 'More actions' });
    expect(button.getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByRole('menu')).toBeNull();
    fireEvent.click(button);
    expect(button.getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Export' }));
    expect(run).toHaveBeenCalledOnce();
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('closes on Escape and on a click outside, and returns focus to the button on Escape', () => {
    render(
      <>
        <Popover label="View options" trigger="View">
          <p>Panel</p>
        </Popover>
        <p>Outside</p>
      </>,
    );
    const button = screen.getByRole('button', { name: 'View options' });
    fireEvent.click(button);
    expect(screen.getByText('Panel')).toBeTruthy();
    fireEvent.keyDown(screen.getByText('Panel'), { key: 'Escape' });
    expect(screen.queryByText('Panel')).toBeNull();
    expect(document.activeElement).toBe(button);
    fireEvent.click(button);
    fireEvent.pointerDown(screen.getByText('Outside'));
    expect(screen.queryByText('Panel')).toBeNull();
  });

  it('moves focus through menu items with the arrow keys', () => {
    render(
      <Popover label="More actions" kind="menu" trigger="More">
        <MenuItem>Import</MenuItem>
        <MenuItem>Export</MenuItem>
      </Popover>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'More actions' }));
    const [a, b] = screen.getAllByRole('menuitem');
    expect(document.activeElement).toBe(a);
    fireEvent.keyDown(a as HTMLElement, { key: 'ArrowDown' });
    expect(document.activeElement).toBe(b);
    fireEvent.keyDown(b as HTMLElement, { key: 'ArrowDown' });
    expect(document.activeElement).toBe(a);
  });
});
