"""Browser integration tests. All page requests are fulfilled locally."""
from pathlib import Path
from playwright.sync_api import sync_playwright

script = Path(__file__).with_name("evaluation.js").read_text(encoding="utf8")
base = "https://yhxt.swjtu.edu.cn/study/teach/evaluation/stu-evaluation-"
fixture = """<meta charset="utf-8"><main></main><script>
const main=document.querySelector("main");
let done=[],answers=[],submits=0,locked=false;
function list(){
 history.replaceState({},'','stu-evaluation-course');
 main.innerHTML='<div class="vxe-table--main-wrapper"><table><tbody>'+['A','B'].map(id=>
 '<tr class="vxe-body--row" rowid="'+id+'"><td></td><td></td><td></td><td>'+id+'</td><td></td><td>测试'+id+'</td><td>'+(done.includes(id)?'已填写':'<button>评价</button>')+'</td></tr>').join('')+'</tbody></table></div>';
 main.querySelectorAll('button').forEach(b=>b.onclick=()=>paper(b.closest('tr').getAttribute('rowid')))
}
function paper(id){
 history.replaceState({},'','stu-evaluation-paper?'+id);
 main.innerHTML='<div>本科课程学生学习体验调查</div><div>选课编号：'+id+'</div><div>当前填写进度：<span>0</span>/12</div><div class="question-list"></div><div class="footer-actions"><button>提交问卷</button></div>';
 main.querySelector('button').onclick=()=>{
 main.insertAdjacentHTML('beforeend','<div class="el-message-box__wrapper">确认提交问卷吗？<div class="el-message-box__btns"><button class="el-button--primary">确定</button></div></div>');
 document.querySelector('.el-button--primary').onclick=()=>{submits++;done.push(id);list();main.insertAdjacentHTML('beforeend','<div class="el-message--success">提交成功</div>')}
 };
 function next(i){
 main.querySelector('span').textContent=i;
 if(i===12)return;
 const el=document.createElement('div');el.className='question-item';
 el.innerHTML='<div class="question-title">'+(i===10?'最满意的方面':i===11?'改进建议':'满意度')+'</div>';
 if(i<10){
 for(const score of [2,4,3,5,1]){
 const label=document.createElement('label');label.className='el-radio option-item'+(locked?' is-disabled':'');
 label.textContent='分值：'+score+'分';label.onclick=()=>{answers.push(score);next(i+1)};el.append(label)
 }
 }else{
 const area=document.createElement('textarea');area.oninput=()=>{answers.push(area.value);next(i+1)};el.append(area)
 }
 main.querySelector('.question-list').append(el)
 }
 next(0)
}
list()
</script>"""
with sync_playwright() as pw:
    browser=pw.chromium.launch(channel="msedge",headless=True)
    page=browser.new_page()
    page.set_default_timeout(5000)
    page.route("**/*",lambda r:r.fulfill(body=fixture,content_type="text/html"))
    page.goto(base+"course")
    assert '2 门' in page.evaluate(script,"status")["message"]
    page.evaluate(script,"open")
    page.evaluate("paper('A')")
    page.click("#one")
    page.get_by_text("已填完",exact=False).wait_for()
    assert page.evaluate("submits") == 0
    choices=page.evaluate("answers")
    assert choices[:10]==[5]*10 and '收获' in choices[10] and '保持' in choices[11]
    page.click("#one")
    page.get_by_text("问卷已有答案",exact=False).wait_for()
    assert page.evaluate("answers")==choices
    page.evaluate("locked=true;answers=[];paper('A')")
    page.click("#one")
    page.evaluate(script,"stop")
    page.locator("#one:enabled").wait_for()
    assert page.evaluate("answers")==[]
    page.evaluate("locked=false;list()")
    page.check("#auto")
    page.once("dialog",lambda d:d.dismiss())
    page.click("#batch")
    assert page.evaluate("submits")==0 and page.evaluate("answers")==[]
    page.on("dialog",lambda d:d.accept())
    page.click("#batch")
    page.get_by_text("已核实本批",exact=False).wait_for(timeout=15000)
    assert page.evaluate("done")==["A","B"] and page.evaluate("submits")==2
    assert page.evaluate("answers")==choices*2
    page.click("#batch")
    page.get_by_text("当前页没有可评价",exact=False).wait_for()
    assert page.evaluate("submits")==2
    print("PASS: list, manual review, reversed scores, comments, existing answers, locked question, stop, cancel, confirmed batch, no duplicate")
    browser.close()
