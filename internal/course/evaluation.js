// Adapted from 1837634311/SWJTU-Auto-Evaluate (MIT, Semibyte 2025).
(action) => {
 const hostID='swjtu-cli-evaluation';
 const old=document.getElementById(hostID);
 const fail=m=>{throw Error(m)};
 const path='/study/teach/evaluation/stu-evaluation-';
 const on=kind=>location.origin==='https://yhxt.swjtu.edu.cn' && location.pathname===path+kind;
 const text=n=>(n?.innerText||n?.textContent||'').trim();
 const all=(q,root=document)=>Array.from(root.querySelectorAll(q));
 const enabled=n=>n && !n.disabled && !n.matches('.is-disabled,[aria-disabled=true]') && n.getClientRects().length;
 const progress=()=>{
  const m=document.body.innerText.match(/填写进度\s*[：:]\s*(\d+)\s*\/\s*(\d+)/);
  return m?{done:Number(m[1]),total:Number(m[2])}:null;
 };
 function list(){
  return all('.vxe-table--main-wrapper tbody tr.vxe-body--row').map(row=>{
   const cells=all('td',row).map(text);
   const fixed=all('.vxe-table--fixed-right-wrapper tbody tr.vxe-body--row').find(r=>r.getAttribute('rowid')===row.getAttribute('rowid'))||row;
   const button=all('button',fixed).find(b=>text(b)==='评价'&&enabled(b));
   return {id:cells[3],name:cells[5],button,done:/已填写|已评价|已提交/.test(text(fixed))};
  }).filter(r=>r.id&&r.name);
 }
 function status(){
  if(on('paper')){
   const p=progress();
   return p?'当前问卷 '+p.done+'/'+p.total+'，已显示 '+all('.question-list > .question-item').length+' 题':'未识别问卷进度，请检查页面';
  }
  if(on('course')){
   const rows=list();
   return '当前页 '+rows.length+' 门，可评价 '+rows.filter(r=>r.button&&!r.done).length+' 门，已完成 '+rows.filter(r=>r.done).length+' 门';
  }
  return '请先打开课程评价页面';
 }
 if(action==='status')return {message:status()};
 if(action==='stop'){old?.dispatchEvent(new Event('stop'));return {message:old?'已停止后续操作，请核对当前问卷':'当前页面没有运行的助手'}}
 if(!on('paper')&&!on('course'))return {error:'请先在教学平台登录并打开课程评价'};
 if(old)return {message:'助手已打开。'+status()};
 const host=document.createElement('div');host.id=hostID;
 const root=host.attachShadow({mode:'open'});
 root.innerHTML='<style>:host{position:fixed;z-index:1900;right:18px;top:72px;width:min(320px,92vw);font:14px/1.55 "Microsoft YaHei",sans-serif;color:#183447}section{background:white;padding:16px;border-radius:14px;box-shadow:0 5px 32px #16334d35;border:1px solid #d6e2eb;max-height:77vh;overflow:auto}header,footer{display:flex;justify-content:space-between;align-items:center;gap:6px}strong{font-size:17px}label{display:block;margin:9px 0}button,textarea,select{padding:7px;border:1px solid #c9d7df;border-radius:6px;font:inherit;color:inherit;background:white}textarea{width:100%;box-sizing:border-box;resize:vertical}button{cursor:pointer}button:disabled{opacity:.5}#one,#batch{background:#07685d;color:white}p{background:#f0f6fa;padding:8px;border-radius:6px}fieldset{border:none;padding:0;margin:0}</style>'+
 '<section><header><strong>课程评价助手</strong><button id="close">关闭</button></header><p id="msg"></p>'+
 '<fieldset><label>统一评分 <select id="score"><option value="5">5 分 · 最高</option><option>4</option><option>3</option><option>2</option><option>1</option></select></label>'+
 '<label>最满意的方面<textarea id="good">课程整体学习体验很好，收获很大，非常满意。</textarea></label>'+
 '<label>改进建议<textarea id="improve">整体非常满意，希望继续保持，暂无其他建议。</textarea></label>'+
 '<label><input type="checkbox" id="auto"> 填完后自动提交（需再次确认）</label></fieldset>'+
 '<footer><button id="one">填写本门</button><button id="batch">批量填写</button><button id="stop" disabled>停止</button></footer></section>';
 document.body.append(host);
 const $=id=>root.getElementById(id);
 const say=s=>$('msg').textContent=s;
 say(status());
 let running=false,cancelled=false;
 function guard(){if(cancelled||!host.isConnected)fail('已停止，请核对当前问卷')}
 async function wait(fn,label,limit=30000){
  const end=Date.now()+limit;
  do{guard();const v=fn();if(v)return v;await new Promise(r=>setTimeout(r,250))}while(Date.now()<end);
  fail(label+'，已停止，请手动核对');
 }
 function lock(active){
  running=active;root.querySelector('fieldset').disabled=active;
  $('one').disabled=$('batch').disabled=active;$('stop').disabled=!active;
 }
 host.addEventListener('stop',()=>{cancelled=true;say('已停止，已发出的提交不能撤回')});
 $('stop').onclick=()=>host.dispatchEvent(new Event('stop'));
 $('close').onclick=()=>{cancelled=true;host.remove()};
 async function fill(expected){
  const p=await wait(()=>on('paper')&&progress(),'未找到问卷');
  const url=location.href;
  const check=()=>{guard();if(location.href!==url||!on('paper'))fail('页面已变化，已停止')};
  const paper=document.body.innerText;
  if(!paper.includes('本科课程学生学习体验调查')||p.total!==12)fail('未识别的问卷类型，请手动处理');
  if(expected&&!paper.split('\n').some(line=>line.replace(/\s/g,'').endsWith('编号：'+expected.id)) )fail('教学班号与列表不一致');
  if(p.done!==0)fail('问卷已有答案，保留原内容，请手动核对');
  for(let i=0;i<p.total;i++){
   say('第 '+(i+1)+' / '+p.total+' 题 · 等待页面允许作答');
   const item=await wait(()=>{
    check();const q=all('.question-list > .question-item')[i];
    if(!q||q.querySelector('.is-disabled,input:disabled,textarea:disabled'))return;
    return q;
   },'题目尚未开放');
   const title=text(item.querySelector('.question-title'));
   const radios=all('label.el-radio.option-item',item);
   const area=item.querySelector('textarea');
   if(i<10&&radios.length===5){
    const matches=radios.filter(r=>Number(text(r).match(/分值\s*[：:]\s*(\d+)\s*分/)?.[1])===Number($('score').value));
    if(matches.length!==1||!enabled(matches[0])||item.querySelector('input:checked,.is-checked'))fail('选项或分值异常，请手动核对');
    matches[0].click();
   }else if(i>=10&&enabled(area)&&!area.readOnly&&!area.value){
    const key=/改进|不足|缺点|建议/.test(title)?'improve':/最满意/.test(title)?'good':null;
    if(!key)fail('评语题目不匹配，已停止');
    const value=$(key).value.trim();
    if(!value||(area.maxLength>=0&&value.length>area.maxLength))fail('评语为空或过长');
    area.focus();area.value=value;
    for(const t of ['input','change'])area.dispatchEvent(new Event(t,{bubbles:true}));
    area.blur();
   }else fail('题型或已有答案不符合预期，已停止');
   await wait(()=>{check();return progress()?.done===i+1},'页面未确认填写进度',12000);
  }
  if(!$('auto').checked){say('已填完，尚未提交。请核对并在学校页面提交。');return}
  const submit=await wait(()=>{check();return all('.footer-actions button').find(b=>enabled(b)&&text(b)==='提交问卷')},'未找到可用的提交按钮');
  if(progress()?.done!==p.total)fail('填写进度变化，未提交');
  const previous=new Set(all('.el-message--success'));
  submit.click();
  const confirmBtn=await wait(()=>all('.el-message-box__wrapper').filter(b=>enabled(b)&&/确认提交问卷/.test(text(b))).map(b=>b.querySelector('.el-message-box__btns .el-button--primary')).find(enabled),'未确认提交弹窗',6000);
  check();confirmBtn.click();
  await wait(()=>{
   const error=all('.el-message--error,.el-message--warning').find(enabled);
   if(error)fail(text(error));
   return all('.el-message--success').some(n=>!previous.has(n)&&enabled(n)&&/成功/.test(text(n)));
  },'提交结果未知，不会重试',12000);
  say('平台提示提交成功');
  if(expected){
   await new Promise(r=>setTimeout(r,1000));
   guard();
   if(location.href===url){
    const back=all('.footer-actions button').find(b=>enabled(b)&&text(b)==='返回');
    back?.click();
   }
  }
 }
 async function run(batch){
  if(running)return;
  cancelled=false;lock(true);
  try{
   if(batch&&!on('course'))fail('请先返回课程评价列表，再批量填写');
   if(!batch&&!on('paper'))fail('请先打开一门课的问卷');
   const queue=batch?list().filter(r=>r.button&&!r.done):[null];
   if(!queue.length)fail('当前页没有可评价的课程');
   const auto=$('auto').checked;
   if(auto&&!confirm('真实提交 '+queue.length+' 份问卷，每道评分题 '+$('score').value+' 分。\n'+(batch?queue.map(r=>r.id+' '+r.name).join('\n'):'当前问卷')+'\n'+$('good').value+'\n'+$('improve').value+'\n确认提交以上评价？'))return;
   for(const row of queue){
    guard();
    if(row){
     const same=list().filter(r=>r.id===row.id&&r.name===row.name&&r.button&&!r.done);
     if(same.length!==1)fail('列表已变化，请重新核对');
     same[0].button.click();
    }
    await fill(row);
    if(!row)return;
    await wait(()=>on('course')&&list().some(r=>r.id===row.id&&r.done),'未核实已填写标记，不会继续',auto?30000:600000);
   }
   say('已核实本批 '+queue.length+' 门课程');
  }catch(e){say(e.message)}finally{lock(false)}
 }
 $('one').onclick=()=>run(false);$('batch').onclick=()=>run(true);
 return {message:'已打开课程评价助手。'+status()};
}
