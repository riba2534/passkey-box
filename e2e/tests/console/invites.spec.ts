import { randomBytes } from 'node:crypto';
import { expect, test } from '@playwright/test';
import { readStackState } from '../../support/stack.ts';

test('an administrator invites two users and the code stops working after both register', async ({ page, browser }) => {
  const { serverUrl, admin } = readStackState();
  await page.goto(serverUrl);
  await page.getByLabel('用户名').fill(admin.username);
  await page.getByLabel('密码', { exact: true }).fill(admin.password);
  await page.getByRole('button', { name: '登录', exact: true }).click();
  await page.getByRole('link', { name: '邀请码' }).click();
  const uses = page.getByLabel('可使用次数');
  await expect(uses).toHaveValue('1');
  await uses.fill('2');
  await page.getByRole('button', { name: '生成邀请码' }).click();
  const dialog = page.getByRole('dialog');
  const code = await dialog.locator('code').innerText();
  await dialog.getByRole('button', { name: '完成' }).click();
  await expect(page.locator('body')).not.toContainText(code);
  const row = page.locator('.subitem').filter({ hasText: code.slice(0, 8) });
  await expect(row).toContainText('剩余 2 次');

  // Each visit uses a fresh browser context so no session cookies are shared.
  for (let n = 1; n <= 3; n++) {
    const guest = await browser.newPage({ viewport: { width: 375, height: 812 } });
    try {
      await guest.goto(serverUrl);
      await guest.getByRole('button', { name: '注册新账户' }).click();
      // The login form has the same username and password labels.
      await expect(guest.getByLabel('邀请码')).toBeVisible();
      const username = 'guest-' + randomBytes(6).toString('hex');
      const password = randomBytes(18).toString('base64url');
      await guest.getByLabel('用户名').fill(username);
      await guest.getByLabel('密码', { exact: true }).fill(password);
      await guest.getByLabel('确认密码').fill(password);
      const submit = guest.getByRole('button', { name: '注册', exact: true });
      if (n === 1) {
        await submit.click();
        await expect(guest.getByRole('alert')).toHaveText('请输入邀请码');
        await guest.getByLabel('用户名').fill('test:name');
        await submit.click();
        await expect(guest.getByRole('alert')).toContainText('用户名不能包含半角冒号');
        await guest.getByLabel('用户名').fill(username);
      }
      await guest.getByLabel('邀请码').fill(code);
      await submit.click();
      if (n === 3) {
        await expect(guest.getByRole('alert')).toContainText('邀请码无效或已用完');
        await expect(guest).toHaveURL(serverUrl + '/#/register');
      } else {
        await expect(guest).toHaveURL(serverUrl + '/#/passkeys');
        await guest.reload();
        await expect(guest.locator('.account-name')).toHaveText(username);
        await expect(guest.locator('a[href="#/invites"]')).toHaveCount(0);
        await page.getByRole('button', { name: '刷新', exact: true }).click();
        await expect(row).toContainText(n === 1 ? '剩余 1 次' : '已用完');
      }
    } finally {
      await guest.close();
    }
  }

  await uses.fill('5');
  await row.getByRole('button', { name: /^撤销邀请码/ }).click();
  await dialog.getByRole('button', { name: '撤销', exact: true }).click();
  await expect(row).toHaveCount(0);
  await expect(uses).toHaveValue('5');
});
