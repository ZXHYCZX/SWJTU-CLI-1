async ({teachId,courseName}) => {
  const path = location.pathname;
  const valid = () => location.origin === 'https://yhxt.swjtu.edu.cn' &&
    path === '/study/teach/selection/result' && location.pathname === path;
  const text = el => el?.innerText?.trim() || '';
  const visible = el => el.getClientRects().length && getComputedStyle(el).visibility === 'visible';
  const all = (root, selector) => Array.from(root.querySelectorAll(selector)).filter(visible);
  const one = list => list.length === 1 ? list[0] : null;
  const button = (root, label) => one(all(root,'button').filter(b =>
    text(b) === label && !b.disabled && !b.matches('.is-disabled,.is-loading,[aria-disabled=true]')));
  const wait = async (fn,ms) => {
    const end = Date.now()+ms;
    while (valid() && Date.now()<end) {
      const value = fn();
      if (value) return value;
      await new Promise(done=>setTimeout(done,150));
    }
  };
  const boxes = () => all(document,'.el-message-box__wrapper');
  const rows = () => all(document,'tr.vxe-body--row').filter(tr => !tr.closest('.vxe-table--fixed-right-wrapper'));
  const main = () => one(rows().filter(tr => tr.getAttribute('rowid') === teachId));
  const busy = () => all(document,'.vxe-loading.is--visible,.el-loading-mask').length;
  const notSent = message => ({outcome:'notsent', message});
  if (!valid()) return notSent('请在独立窗口打开官网「选课结果查询」页面并确认目标课程在列表中');
  if (boxes().length) return notSent('请先处理官网已有对话框');
  const row = main();
  if (!row) return notSent('未找到唯一匹配的已选课程，请在官网选课结果页确认');
  const cells = Array.from(row.cells,text);
  if (!cells.includes(teachId) || (courseName && !cells.includes(courseName))) return notSent('课程信息与班号不匹配，请手动核对');
  const withdraw = button(row,'退课') || button(row,'提交退课申请');
  if (!withdraw) return notSent('该课程当前不可退课，请手动核对');
  withdraw.click();
  const box = await wait(()=>one(boxes()),8000);
  if (!box) return notSent('官网未弹出退课确认，请核对页面');
  const title = text(box.querySelector('.el-message-box__title'));
  const message = text(box.querySelector('.el-message-box__message'));
  const name = message.match(/^确定要退掉《(.+)》吗？此操作不可撤销。$/)?.[1];
  const confirm = button(box,'确定退课');
  const current = main();
  if (!valid() || title !== '确认退课' || !name || !confirm || busy() ||
      !current || !Array.from(current.cells,text).includes(name) ||
      (courseName && courseName !== name))
    return notSent('官网确认内容不匹配，请手动核对');
  const previous = new Set(all(document,'.el-message'));
  confirm.click();
  // A page message is advisory; the caller still checks the enrolled-course list.
  // The confirm box may remain visible briefly while its closing animation runs, so
  // only new messages or the row leaving the table count as an outcome here.
  const outcome = await wait(()=>{
    const msgs = all(document,'.el-message').filter(m=>!previous.has(m));
    const limited = msgs.find(m=>/频繁|过快|限流|429/.test(text(m)));
    if (limited) return {outcome:'limited', message:text(limited)};
    const failed = msgs.find(m=>m.classList.contains('el-message--error'));
    if (failed) return {outcome:'error', message:text(failed)};
    const passed = msgs.find(m=>m.classList.contains('el-message--success'));
    if (passed) return {outcome:'ok', message:text(passed)};
    const now = main();
    if (!now || (!button(now,'退课') && !button(now,'提交退课申请'))) return {outcome:'ok', message:'课程已从列表移除'};
    if (msgs.length) return {outcome:'unknown', message:msgs.map(text).join(' | ')};
    return '';
  },60000);
  return outcome || {outcome:'unknown', message:'官网未返回明确结果'};
}
