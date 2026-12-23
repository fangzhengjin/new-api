/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import assert from 'node:assert/strict'

import { afterEach, beforeEach, describe, test, vi } from 'vitest'

import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import type {
  ChannelNormalizationData,
  ChannelNormalizationSelection,
} from '../channel-setup'

const mocks = vi.hoisted(() => ({
  getCurrentChannelNormalization: vi.fn(),
  startChannelNormalization: vi.fn(),
  applyChannelNormalization: vi.fn(),
}))

vi.mock('../channel-setup', () => ({
  getCurrentChannelNormalization: mocks.getCurrentChannelNormalization,
  startChannelNormalization: mocks.startChannelNormalization,
  applyChannelNormalization: mocks.applyChannelNormalization,
}))

const { fireEvent, render, screen, waitFor } =
  await import('@testing-library/react')
const { createInstance } = await import('i18next')
const { I18nextProvider, initReactI18next } = await import('react-i18next')
const { QueryClient, QueryClientProvider } =
  await import('@tanstack/react-query')
const { createMemoryHistory, createRootRoute, createRouter, RouterProvider } =
  await import('@tanstack/react-router')
const { ChannelNormalization } = await import('../channel-normalization')

const i18n = createInstance()
await i18n.use(initReactI18next).init({ lng: 'en' })

// One succeeded scan with a single channel that adds one model. The default
// selection therefore holds the addition plus mandatory sorting: 2 actions on
// 1 channel.
const normalizationData: ChannelNormalizationData = {
  task: {
    task_id: 'task-1',
    status: 'succeeded',
    result: {
      summary: { scanned: 1, changed: 1, skipped: 0, failed: 0 },
      items: [
        {
          channel_id: 7,
          snapshot_hash: 'snapshot',
          add_models: ['gpt-5.6-sol'],
          sort_changed: false,
        },
      ],
    },
  },
  channels: {
    '7': {
      name: 'example',
      models: ['gpt-5.5'],
      model_mapping: {},
    },
  },
}

async function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  const rootRoute = createRootRoute({
    component: () => (
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <ChannelNormalization />
        </I18nextProvider>
      </QueryClientProvider>
    ),
  })
  const router = createRouter({
    routeTree: rootRoute,
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(<RouterProvider router={router} />)
  await screen.findByRole('button', { name: 'Apply selected changes' })
}

describe('channel normalization apply confirmation', () => {
  beforeEach(() => {
    mocks.getCurrentChannelNormalization
      .mockReset()
      .mockResolvedValue(normalizationData)
    mocks.applyChannelNormalization.mockReset()
    useAuthStore.setState((state) => ({
      auth: {
        ...state.auth,
        user: { id: 1, username: 'root', role: ROLE.SUPER_ADMIN },
      },
    }))
  })

  afterEach(() => {
    useAuthStore.setState((state) => ({
      auth: { ...state.auth, user: null },
    }))
  })

  test('opens the confirmation with the atomic-update notice and counts, and closes on cancel', async () => {
    await renderPage()

    fireEvent.click(
      screen.getByRole('button', { name: 'Apply selected changes' })
    )

    assert.ok(screen.getByText('应用规范化修改？'))
    assert.ok(
      screen.getByText(
        '所有选中渠道将以原子方式更新。如果扫描后任一渠道发生变化，则不会应用任何修改，必须重新扫描。'
      )
    )
    // The notice appears twice while the dialog is open: page footer and dialog.
    assert.equal(screen.getAllByText('已选变更：2 · 渠道：1').length, 2)
    assert.equal(
      screen
        .getByRole('button', { name: 'Apply changes' })
        .hasAttribute('disabled'),
      false
    )

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => {
      assert.equal(screen.queryByText('应用规范化修改？'), null)
    })
    assert.equal(mocks.applyChannelNormalization.mock.calls.length, 0)
  })

  test('applies the selected changes for the completed task and closes the confirmation', async () => {
    mocks.applyChannelNormalization.mockResolvedValue({ updated: 1 })
    await renderPage()

    fireEvent.click(
      screen.getByRole('button', { name: 'Apply selected changes' })
    )
    fireEvent.click(screen.getByRole('button', { name: 'Apply changes' }))

    await waitFor(() => {
      assert.equal(mocks.applyChannelNormalization.mock.calls.length, 1)
    })
    const payload = mocks.applyChannelNormalization.mock.calls[0][0] as {
      task_id: string
      channels: ChannelNormalizationSelection[]
    }
    assert.equal(payload.task_id, 'task-1')
    assert.equal(payload.channels.length, 1)
    assert.equal(payload.channels[0].channel_id, 7)
    assert.deepEqual(payload.channels[0].add_models, ['gpt-5.6-sol'])
    assert.equal(payload.channels[0].sort_models, true)

    await waitFor(() => {
      assert.equal(screen.queryByText('应用规范化修改？'), null)
    })
  })
})
