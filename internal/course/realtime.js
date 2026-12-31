async ({teachId,courseName,courseCode}) => {
  const path = location.pathname;
  const valid = () => location.origin === 'https://yhxt.swjtu.edu.cn' &&
    /^\/study\/teach\/selection\/(no)?class\/?$/.test(path) && location.pathname === path;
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
  const main = () => one(all(document,'.vxe-table--main-wrapper tr.vxe-body--row')
    .filter(tr=>tr.getAttribute('rowid')===teachId));
  const busy = () => all(document,'.vxe-loading.is--visible,.el-loading-mask').length;
  if (!valid()) return '请在独立窗口打开官网「选修其他课程」或「按优选班选课」并查到目标班号';
  if (boxes().length) return '请先处理官网已有对话框';
  if (!main() && courseName) {
    const field = one(all(document,'input[placeholder="课程名称/代码/教师"]'));
    const query = button(document,'查询');
    if (field && query && !busy()) {
      field.value = courseName;
      field.dispatchEvent(new Event('input',{bubbles:true}));
      await Promise.resolve();
      if (!valid() || field.value !== courseName || !query.isConnected) return '查询页面已变化';
      query.click();
    }
  }
  function match() {
    const tr=main();
    if (!tr || busy()) return;
    const cells=Array.from(tr.cells,text);
    if (!cells.includes(teachId) || (courseCode && !cells.includes(courseCode)) ||
        (courseName && !cells.includes(courseName))) return;
    const table=tr.closest('.vxe-table') || tr.parentElement;
    const fixed=one(all(table,'.vxe-table--fixed-right-wrapper tr.vxe-body--row')
      .filter(r=>r.getAttribute('rowid')===teachId));
    const select=button(fixed || tr,'选课');
    if (!select) return;
    return {tr,select,cells};
  }
  const row=await wait(match,18000);
  if (!row || boxes().length) return '未找到唯一匹配且可选的班号，请在官网查到该班并确认可选';
  row.select.click();
  const box=await wait(()=>one(boxes()),8000);
  if (!box) return '官网未弹出选课确认，请核对选课规则';
  const title=text(box.querySelector('.el-message-box__title'));
  const message=text(box.querySelector('.el-message-box__message'));
  const name=message.match(/^确定要选择课程[“”"](.+)[”"]吗[？?]$/)?.[1];
  const confirm=button(box,'确定');
  if (!valid() || title!=='选课确认' || !name || !row.cells.includes(name) ||
      (courseName && courseName!==name) || !confirm || main()!==row.tr ||
      !Array.from(row.tr.cells,text).includes(teachId)) return '官网确认内容不匹配，请手动核对';
  const previous=new Set(all(document,'.el-message'));
  confirm.click();
  // Only the subsequent enrolled-course query can establish success.
  const outcome=await wait(()=>{
    const extra=one(boxes());
    if (extra && text(extra.querySelector('.el-message-box__title')).includes('冲突')) {
      button(extra,'取消')?.click();
      return true;
    }
    const messages=all(document,'.el-message').filter(m=>!previous.has(m)).map(text);
    if (messages.some(m=>/频繁|过快|限流|429/.test(m))) return 'limited';
    return messages.length || (main() && Array.from(main().cells,text).includes('已选课'));
  },60000);
  return outcome==='limited' ? 'limited' : '';
}
