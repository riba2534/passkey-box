// 邀请码 (admin): only the creation dialog ever holds a complete code.

import {
  state, h, icon, iconButton, api, errText, toast, toastError, renderShell, go, openModal,
  confirmDelete, singlePage, emptyState, loading, field, copyAction, fmtDateTime,
} from '../core.js';

const MAX_USES = 10000;
let current = null;

export default {
  id: 'invites',
  title: '邀请码',
  icon: 'user-plus',
  adminOnly: true,
  async load(route) {
    const view = { route };
    current = view;
    try {
      view.invites = (await api('GET', '/admin/invites')).invites;
    } catch (err) {
      view.error = err;
    }
  },
  render: () => renderInvites(current),
  reset: () => { current = null; },
};

// Ignore replies after navigation, session loss or a change of account.
function active(view) {
  return current === view && state.route === view.route && state.me?.is_admin;
}

function showCode(invite, code) {
  openModal('邀请码已生成', (close) => [
    h('div', { class: 'modal-body' },
      h('p', null, `邀请码 #${invite.id} 可使用 ${invite.max_uses} 次。完整邀请码只显示一次，请在关闭前复制。`),
      h('div', { class: 'agent-secret' }, h('code', null, code), copyAction(code, '邀请码'))),
    h('div', { class: 'modal-foot' },
      h('button', { type: 'button', class: 'btn btn-primary', onclick: close }, '完成')),
  ]);
}

function inviteForm(view) {
  const url = location.origin + '/#/register';
  const count = h('input', {
    class: 'input', id: 'invite-uses', name: 'max_uses', type: 'number', inputmode: 'numeric',
    min: 1, max: MAX_USES, required: true, value: view.maxUses ?? 1, disabled: view.creating,
    oninput: (e) => { view.maxUses = e.target.value; },
    'aria-describedby': 'invite-range',
  });
  const onSubmit = async (e) => {
    e.preventDefault();
    if (view.creating) return;
    view.maxUses = count.valueAsNumber;
    view.creating = true;
    renderShell();
    try {
      const { invite, code } = await api('POST', '/admin/invites', { max_uses: view.maxUses });
      if (!active(view)) return;
      view.invites.unshift(invite);
      view.maxUses = 1;
      showCode(invite, code);
    } catch (err) {
      if (active(view)) toastError(err, { invalid_request: `可使用次数必须是 1 到 ${MAX_USES} 之间的整数` });
    } finally {
      view.creating = false;
      if (active(view)) renderShell();
    }
  };
  return h('form', { class: 'card', onsubmit: onSubmit },
    field('注册链接', url, { mono: true, actions: [copyAction(url, '注册链接')] }),
    h('div', { class: 'field' },
      h('div', { class: 'field-main' },
        h('label', { class: 'field-label', for: count.id }, '可使用次数'),
        h('span', { class: 'form-hint', id: 'invite-range' }, `（1 至 ${MAX_USES} 次）`),
        h('div', { class: 'label-edit' }, count,
          h('button', { type: 'submit', class: 'btn btn-primary', disabled: view.creating }, icon('plus'), '生成邀请码')))));
}

async function revoke(view, invite) {
  const revoked = await confirmDelete({
    title: '撤销邀请码？',
    message: `邀请码 #${invite.id}（${invite.prefix}…）将立即失效。已注册的账户不受影响。`,
    confirmText: '撤销',
  }, `/admin/invites/${invite.id}`);
  if (!revoked || !active(view)) return;
  view.invites = view.invites.filter((i) => i.id !== invite.id);
  toast('邀请码已撤销');
  renderShell();
}

function inviteRow(view, invite) {
  const left = invite.max_uses - invite.used_count;
  const remove = iconButton('trash', `撤销邀请码 #${invite.id}`, () => revoke(view, invite), 'danger');
  remove.disabled = !!view.creating;
  return h('div', { class: 'subitem' },
    h('div', { class: 'item-main' },
      h('div', { class: 'item-title' },
        h('span', { class: 'text' }, `#${invite.id} · ${invite.prefix}…`),
        h('span', { class: left ? 'badge green' : 'badge gray' }, left ? `剩余 ${left} 次` : '已用完')),
      h('div', { class: 'item-meta agent-token-meta' },
        `已用 ${invite.used_count} / ${invite.max_uses} 次 · 创建于 ${fmtDateTime(invite.created_at)}`)),
    remove);
}

function renderInvites(view) {
  const enabled = state.info.allow_register;
  const intro = enabled
    ? '把注册链接和邀请码发给受邀人。每成功注册一个普通账户，剩余次数减一。'
    : '服务器未开启注册。已有邀请码暂时无法使用，仍可查看和撤销。';
  let body;
  if (view.error) {
    body = h('div', { class: 'card' }, emptyState('alert', '无法加载邀请码', errText(view.error),
      h('button', { type: 'button', class: 'btn btn-sm', onclick: () => go('#/invites') }, icon('refresh'), '重试')));
  } else if (!view.invites) {
    body = loading();
  } else {
    body = [
      enabled ? inviteForm(view) : null,
      h('div', { class: 'section-head' },
        h('h3', { class: 'section-title' }, '已生成的邀请码'),
        h('button', { type: 'button', class: 'section-link', disabled: view.creating, onclick: () => go('#/invites') }, '刷新')),
      h('div', { class: 'card' }, view.invites.length
        ? view.invites.map((i) => inviteRow(view, i))
        : emptyState('user-plus', '还没有邀请码')),
    ];
  }
  return singlePage('邀请码', intro, body);
}
