# 邮件投递设计

一封邮件可以有多个收件人。系统为每位收件人单独记录投递结果，只重试暂时失败的地址。

## 类图 · 邮件与投递记录

每条投递记录只属于一封邮件。删除邮件时，一并删除它的投递记录。

```mu-html height=156
<figure class="uml" aria-label="一封邮件组合一到多条投递记录">
  <article class="entity">
    <header>邮件</header>
    <section>− 编号：字符串<br>− 主题：字符串</section>
    <section>+ 添加收件人()<br>+ 提交()</section>
  </article>
  <div class="edge composition back">
    <span>包含</span><small>1</small><small>1..*</small>
  </div>
  <article class="entity">
    <header>投递记录</header>
    <section>− 地址：字符串<br>− 状态：枚举</section>
    <section>+ 标记成功()<br>+ 安排重试()</section>
  </article>
</figure>
```

实心菱形指向整体。重复发送同一封邮件时，复用已有记录。

## 时序图 · 一次投递

客户端拿到的是任务编号。只有邮件网关确认接收后，投递服务才将记录标为成功。

```mu-html height=282
<figure class="sequence" aria-label="提交、受理、投递与结果查询">
  <header class="actors"><b>客户端</b><b>投递服务</b><b>邮件网关</b></header>
  <div class="edge call" style="--from:1;--to:2"><span>提交邮件</span></div>
  <div class="edge reply" style="--from:2;--to:1"><span>返回任务编号</span></div>
  <div class="edge call" style="--from:2;--to:3"><span>发送邮件</span></div>
  <div class="edge reply" style="--from:3;--to:2"><span>确认接收</span></div>
  <div class="edge call" style="--from:1;--to:2"><span>查询进度</span></div>
  <div class="edge reply" style="--from:2;--to:1"><span>投递成功</span></div>
</figure>
```

实线表示调用，虚线表示返回。查询只读本地记录，不会触发第二次发送。

## 组件图 · 投递边界

业务系统只依赖投递接口。投递服务负责去重和重试，网关适配器负责协议转换。

```mu-html height=78 narrow=324
<figure class="uml stack" aria-label="业务系统依赖投递服务，投递服务依赖网关适配器">
  <article class="component"><header>业务系统</header><small>生成通知</small></article>
  <div class="edge dependency"><span>投递接口</span></div>
  <article class="component"><header>投递服务</header><small>去重与重试</small></article>
  <div class="edge dependency"><span>发送接口</span></div>
  <article class="component"><header>网关适配器</header><small>协议转换</small></article>
</figure>
```

更换邮件供应商时，只需替换适配器。

## 接口实现 · 重试策略

同一接口可以实现不同的退避算法。这里只用一处蓝色标出本次调整的策略。

```mu-html height=110
<style>
.retry { --radius: 0; }
.retry .changed { --node-border: #52718e; }
.retry .changed header { color: #375d7c; }
.retry .edge { --line: #52718e; }
</style>
<figure class="uml retry" aria-label="指数退避实现重试策略接口">
  <article class="entity changed">
    <header>指数退避</header>
    <section>− 上限：时长<br>+ 下次间隔()</section>
  </article>
  <div class="edge realization"><span>实现</span></div>
  <article class="entity">
    <header><small>«interface»</small>重试策略</header>
    <section>+ 下次间隔()</section>
  </article>
</figure>
```

间隔随失败次数递增，达到上限后保持不变。

| 结果 | 后续操作 |
| --- | --- |
| 暂时失败 | 按策略重试 |
| 地址无效 | 停止投递 |

## 关系速查

同一条线，端点表示关系的种类，虚实表示不同的语义。菱形放在整体一端，空心三角指向父类或接口。

```mu-html height=318
<style>
.relations { display: grid; row-gap: 18px; }
.relations .entity { padding: 7px 3px; }
.relations .uml { grid-template-columns: 2fr 1fr 2fr; }
.relations .entity { grid-column: auto; }
</style>
<figure class="relations">
  <div class="uml">
    <div class="entity">邮件</div>
    <div class="edge"><span>关联</span></div>
    <div class="entity">发件人</div>
  </div>
  <div class="uml">
    <div class="entity">投递服务</div>
    <div class="edge dependency"><span>依赖</span></div>
    <div class="entity">邮件网关</div>
  </div>
  <div class="uml">
    <div class="entity">通知邮件</div>
    <div class="edge inheritance"><span>继承</span></div>
    <div class="entity">邮件</div>
  </div>
  <div class="uml">
    <div class="entity">指数退避</div>
    <div class="edge realization"><span>实现</span></div>
    <div class="entity">重试策略</div>
  </div>
  <div class="uml">
    <div class="entity">通讯组</div>
    <div class="edge aggregation back"><span>聚合</span></div>
    <div class="entity">联系人</div>
  </div>
  <div class="uml">
    <div class="entity">邮件</div>
    <div class="edge composition back"><span>组合</span></div>
    <div class="entity">投递记录</div>
  </div>
</figure>
```
