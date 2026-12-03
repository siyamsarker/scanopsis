// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import {
  forgetRecentServices,
  readRecentServices,
  recentServicesKey,
  recordRecentService,
} from './recentServices';

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe('recent services', () => {
  it('moves a repeat to the front without duplicating it', () => {
    [1, 2, 3, 2].forEach(recordRecentService);
    expect(readRecentServices()).toEqual([2, 3, 1]);
  });

  it('keeps five', () => {
    [1, 2, 3, 4, 5, 6, 7].forEach(recordRecentService);
    expect(readRecentServices()).toEqual([7, 6, 5, 4, 3]);
  });

  it('reads nothing from missing, corrupt or odd values', () => {
    expect(readRecentServices()).toEqual([]);
    localStorage.setItem(recentServicesKey, 'not json');
    expect(readRecentServices()).toEqual([]);
    localStorage.setItem(recentServicesKey, '{"a":1}');
    expect(readRecentServices()).toEqual([]);
    localStorage.setItem(recentServicesKey, '[1,"x",null,3]');
    expect(readRecentServices()).toEqual([1, 3]);
  });

  it('survives blocked storage', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('blocked');
    });
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('blocked');
    });
    expect(readRecentServices()).toEqual([]);
    expect(() => recordRecentService(1)).not.toThrow();
  });

  it('forgets the history, and survives blocked storage doing so', () => {
    recordRecentService(4);
    forgetRecentServices();
    expect(localStorage.getItem(recentServicesKey)).toBeNull();
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => {
      throw new Error('blocked');
    });
    expect(() => forgetRecentServices()).not.toThrow();
  });
});
