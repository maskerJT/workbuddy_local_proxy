#import <Cocoa/Cocoa.h>
#import <dispatch/dispatch.h>
#import "controls_darwin.h"
extern void wbAction(int,int);
static NSDictionary *layout;
extern void wbTick(void);

static NSWindow *panel;
static NSStatusItem *item;
static NSMenuItem *metrics, *credential, *mcpStatus, *modelStatus;
static BOOL stopping, preferAI=YES;
static NSTextField *version, *summary, *endpoint, *geminiEndpoint, *mode, *tip, *notice, *modelHint;
static NSPopUpButton *model;
static NSButton *fixModel;
static NSTextField *chatBadge, *mcpBadge;
static NSSegmentedControl *choice;
static NSMutableDictionary<NSNumber *, NSButton *> *buttons;

static NSColor *rgb(unsigned value){
    return [NSColor colorWithSRGBRed:((value>>16)&255)/255.0 green:((value>>8)&255)/255.0 blue:(value&255)/255.0 alpha:1];
}
enum { ink=0x152F3E, muted=0x526A79, teal=0x086D63, surface=0xF2F6F7, white=0xFFFFFF };

static void activate(void){
    if (@available(macOS 14.0,*)) [NSApp activate];
    else [NSApp activateIgnoringOtherApps:YES];
}

static void bringForward(void){
    if(panel.miniaturized)[panel deminiaturize:nil];
    [panel makeKeyAndOrderFront:nil];
    activate();
}

static void showError(NSString *message){
    activate();
    NSAlert *alert=[NSAlert new];
    alert.alertStyle=NSAlertStyleWarning;
    alert.messageText=@"WorkBuddy Proxy";
    alert.informativeText=message;
    [alert addButtonWithTitle:@"好"];
    [alert runModal];
}
void wbAlert(const char *message){
    @autoreleasepool{[NSApplication sharedApplication];showError(@(message));}
}

// Default to cancellation for paid actions and configuration changes.
static BOOL question(NSString *title,NSString *details,NSString *positive){
    activate();
    NSAlert *alert=[NSAlert new];
    alert.messageText=title;
    alert.informativeText=details;
    NSButton *cancel=[alert addButtonWithTitle:@"取消"];
    NSButton *yes=[alert addButtonWithTitle:positive];
    cancel.keyEquivalent=@"\r";
    yes.keyEquivalent=@"";
    alert.window.level=NSFloatingWindowLevel;
    [alert.window center];
    return [alert runModal]==NSAlertSecondButtonReturn;
}
int wbConfirm(const char *title,const char *details,const char *positive){
    return question(@(title),@(details),@(positive));
}
int wbProfile(void){
    NSAlert *a=[NSAlert new];
    a.messageText=@"检查哪个 WorkBuddy 配置？";
    a.informativeText=@"请核对「添加 MCP 服务器」中显示的路径。\n\nWorkBuddy AI     ~/.workbuddy-ai/mcp.json\nWorkBuddy          ~/.workbuddy/mcp.json";
    [a addButtonWithTitle:@"取消"];
    [a addButtonWithTitle:@"WorkBuddy AI"];
    [a addButtonWithTitle:@"WorkBuddy"];
    NSModalResponse r=[a runModal];
    return r==NSAlertSecondButtonReturn?1:(r==NSAlertThirdButtonReturn?2:0);
}
int wbCopy(const char *text){
    NSPasteboard *pasteboard=NSPasteboard.generalPasteboard;
    [pasteboard clearContents];
    return [pasteboard setString:@(text) forType:NSPasteboardTypeString];
}
int wbApprove(const char *message){
    @autoreleasepool{
        NSString *details=@(message);
        __block BOOL accepted=NO;
        dispatch_sync(dispatch_get_main_queue(),^{
            if(stopping||!details||NSApp.modalWindow)return;
            NSRunningApplication *previous=NSWorkspace.sharedWorkspace.frontmostApplication;
            accepted=question(@"允许生成一张图片？",details,@"生成 1 张");
            if(NSApp.active && previous && !previous.terminated)[previous activateWithOptions:0];
        });
        return accepted;
    }
}

void wbClose(void){
    if(stopping)return;
    stopping=YES;
    [NSApp stop:nil];
    [NSApp postEvent:[NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint
        modifierFlags:0 timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0] atStart:YES];
}
void wbFailure(void){
    dispatch_async(dispatch_get_main_queue(),^{
        showError(@"对话服务已停止，请重新打开 WorkBuddy Proxy。");
        wbClose();
    });
}
void wbFolder(void){
    NSString *path=[NSHomeDirectory() stringByAppendingPathComponent:@"WorkBuddy Images"];
    if(![NSFileManager.defaultManager createDirectoryAtPath:path withIntermediateDirectories:YES attributes:@{NSFilePosixPermissions:@0700} error:NULL] ||
      ![NSWorkspace.sharedWorkspace openURL:[NSURL fileURLWithPath:path isDirectory:YES]]){
        showError(@"无法打开 WorkBuddy Images 文件夹。");
    }
}
void wbLaunch(int ai,int foreground){
    NSArray *names=ai?@[@"WorkBuddy AI.app",@"WorkBuddy.app"]:@[@"WorkBuddy.app",@"WorkBuddy AI.app"];
    for(NSString *name in names) {
        for(NSString *folder in @[@"/Applications",[NSHomeDirectory() stringByAppendingPathComponent:@"Applications"]]){
            NSString *path=[folder stringByAppendingPathComponent:name];
            if(![NSFileManager.defaultManager fileExistsAtPath:path])continue;
            NSURL *url=[NSURL fileURLWithPath:path isDirectory:YES];
            if(!foreground) {
                for(NSRunningApplication *app in NSWorkspace.sharedWorkspace.runningApplications){
                    if([app.bundleURL.path isEqualToString:path])return;
                }
            }
            NSWorkspaceOpenConfiguration *configuration=NSWorkspaceOpenConfiguration.configuration;
            configuration.activates=foreground;
            configuration.createsNewApplicationInstance=NO;
            [NSWorkspace.sharedWorkspace openApplicationAtURL:url configuration:configuration
                completionHandler:^(NSRunningApplication *app,NSError *error){
                    if(error)dispatch_async(dispatch_get_main_queue(),^{showError(@"代理已运行，请手动打开 WorkBuddy。");});
                }];
            return;
        }
    }
    if(foreground)showError(@"未在应用程序目录找到 WorkBuddy，请手动打开客户端。");
}

@interface WBPlane : NSView
@end
@implementation WBPlane
-(BOOL)isFlipped{return YES;}
@end

// Keep native push-button interaction, keyboard focus and Accessibility.
@interface WBButton : NSButton
@property(nonatomic,copy) NSString *symbolName;
@property(nonatomic) BOOL primary;
@end
@implementation WBButton
-(BOOL)isFlipped{return YES;}
-(BOOL)acceptsFirstResponder{return self.enabled;}
-(void)drawRect:(NSRect)dirty{
    BOOL down=self.highlighted;
    NSRect r=NSInsetRect(self.bounds,0.5,0.5);
    NSBezierPath *path=[NSBezierPath bezierPathWithRoundedRect:r xRadius:9 yRadius:9];
    BOOL link=self.tag==WBPrompt || self.tag==WBGeminiPrompt;
    NSColor *color=self.enabled?rgb(link?teal:(self.primary?white:ink)):rgb(0x78929A);
    [rgb(self.primary?(down?0x05564E:teal):(down?0xE0EEED:white)) setFill];[path fill];
    if(!link){[rgb(self.primary?teal:0xCDDCE0) setStroke];path.lineWidth=1;[path stroke];}
    NSDictionary *attrs=@{NSFontAttributeName:[NSFont systemFontOfSize:13 weight:NSFontWeightMedium],NSForegroundColorAttributeName:color};
    NSSize sz=[self.title sizeWithAttributes:attrs];
    NSImage *symbol=self.symbolName?[NSImage imageWithSystemSymbolName:self.symbolName accessibilityDescription:nil]:nil;
    CGFloat x=round((NSWidth(r)-sz.width-(symbol?21:0))/2.0);
    if(symbol){
        NSImage *painted=[symbol copy];
        painted.template=NO;
        [painted lockFocus];
        [color setFill];NSRectFillUsingOperation(NSMakeRect(0,0,painted.size.width,painted.size.height),NSCompositingOperationSourceIn);
        [painted unlockFocus];
        CGFloat factor=MIN(15.0/painted.size.width,15.0/painted.size.height);
        NSSize size=NSMakeSize(painted.size.width*factor,painted.size.height*factor);
        [painted drawInRect:NSMakeRect(x,round((NSHeight(r)-size.height)/2),size.width,size.height)
          fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1 respectFlipped:YES hints:nil];
        x+=21;
    }
    [self.title drawAtPoint:NSMakePoint(x,round((NSHeight(self.bounds)-sz.height)/2)) withAttributes:attrs];
}
@end

static WBPlane *box(NSView *parent,NSRect frame,CGFloat radius,unsigned background){
    WBPlane *v=[[WBPlane alloc] initWithFrame:frame];
    v.wantsLayer=YES;
    v.layer.backgroundColor=rgb(background).CGColor;
    v.layer.cornerRadius=radius;
    [parent addSubview:v];
    return v;
}
static NSTextField *text(NSView *parent,NSString *str,NSRect frame,CGFloat size,NSFontWeight weight,unsigned color){
    NSTextField *field=[NSTextField labelWithString:str];
    field.frame=frame;
    field.font=[NSFont systemFontOfSize:size weight:weight];
    field.textColor=rgb(color);
    field.lineBreakMode=NSLineBreakByTruncatingTail;
    [parent addSubview:field];
    return field;
}
static WBButton *button(NSView *v,id delegate,NSInteger tag,NSString *title,NSString *symbol,NSRect frame){
    WBButton *b=[[WBButton alloc] initWithFrame:frame];
    [b setButtonType:NSButtonTypeMomentaryChange];
    b.bordered=NO;b.title=title;b.symbolName=symbol;
    b.tag=tag;b.target=delegate;b.action=@selector(performControl:);b.primary=tag==WBLaunch;
    b.focusRingType=NSFocusRingTypeExterior;
    [v addSubview:b];buttons[@(tag)]=b;
    return b;
}
static NSRect boundsFor(NSDictionary *f){
    return NSMakeRect([f[@"X"] doubleValue],[f[@"Y"] doubleValue],
                      [f[@"W"] doubleValue],[f[@"H"] doubleValue]);
}
static NSRect frame(NSString *name){return boundsFor(layout[name]);}
static NSTextField *badge(NSView *v,NSRect bounds){
    WBPlane *bg=box(v,bounds,14,0xDBF4EC);
    NSTextField *field=text(bg,@"",NSMakeRect(0,5,bounds.size.width,21),12.5,NSFontWeightMedium,teal);
    field.alignment=NSTextAlignmentCenter;
    return field;
}
static void colorBadge(NSTextField *field,NSString *label,BOOL good){
    field.superview.layer.backgroundColor=rgb(good?0xDFF5EE:0xFFF1DA).CGColor;
    field.textColor=rgb(good?teal:0x85520F);
    field.stringValue=[@"●  " stringByAppendingString:label];
}
static NSTextField *valueRow(NSView *v,NSString *label,NSRect bounds){
    WBPlane *row=box(v,bounds,8,0xF2F6F7);
    text(row,label,NSMakeRect(14,10,62,20),13,NSFontWeightMedium,muted);
    NSTextField *f=text(row,@"",NSMakeRect(81,9,370,22),15,NSFontWeightRegular,ink);
    f.font=[NSFont monospacedSystemFontOfSize:14 weight:NSFontWeightMedium];
    f.selectable=YES;
    return f;
}

static void buildWindow(id delegate){
    buttons=[NSMutableDictionary new];
    NSRect bounds=frame(@"Window");
    panel=[[NSWindow alloc] initWithContentRect:bounds styleMask:NSWindowStyleMaskTitled|NSWindowStyleMaskClosable|
          NSWindowStyleMaskMiniaturizable|NSWindowStyleMaskFullSizeContentView backing:NSBackingStoreBuffered defer:NO];
    panel.releasedWhenClosed=NO;
    panel.title=@"WorkBuddy Proxy";
    panel.titleVisibility=NSWindowTitleHidden;
    panel.titlebarAppearsTransparent=YES;
    panel.movableByWindowBackground=YES;
    panel.backgroundColor=rgb(surface);
    panel.appearance=[NSAppearance appearanceNamed:NSAppearanceNameAqua];
    [panel center];
    WBPlane *v=[[WBPlane alloc]initWithFrame:bounds];
    panel.contentView=v;
    NSImageView *icon=[[NSImageView alloc] initWithFrame:frame(@"Icon")];
    icon.image=NSApp.applicationIconImage;
    icon.imageScaling=NSImageScaleProportionallyUpOrDown;
    [v addSubview:icon];
    text(v,@"WorkBuddy Proxy",frame(@"Title"),24,NSFontWeightBold,ink);
    version=text(v,@"",frame(@"Version"),13,NSFontWeightRegular,muted);
    box(v,frame(@"Chat"),17,white);
    text(v,layout[@"ChatText"],frame(@"ChatTitle"),18,NSFontWeightSemibold,ink);
    chatBadge=badge(v,frame(@"ChatBadge"));
    summary=text(v,@"",frame(@"Summary"),13.5,NSFontWeightRegular,muted);
    NSArray *rows=layout[@"RowLabels"];
    endpoint=valueRow(v,rows[0],frame(@"GPT"));
    endpoint.toolTip=@"在 WorkBuddy 使用 OpenAI 密钥，开启 Responses API，关闭自定义协议。";
    WBPlane *row=box(v,frame(@"Model"),8,0xF2F6F7);
    text(row,rows[1],NSMakeRect(14,10,62,20),13,NSFontWeightMedium,muted);
    model=[[NSPopUpButton alloc] initWithFrame:frame(@"Picker") pullsDown:NO];
    model.font=[NSFont monospacedSystemFontOfSize:13 weight:NSFontWeightMedium];
    model.accessibilityLabel=@"GPT 对话模型";
    model.toolTip=@"选择要复制的模型名。勾选「固定使用」后，本次对话转发才会使用所选模型。";
    model.target=delegate;model.action=@selector(selectModel:);
    [v addSubview:model];
    fixModel=[NSButton checkboxWithTitle:layout[@"FixText"] target:delegate action:@selector(performControl:)];
    fixModel.tag=WBFixModel;
    fixModel.frame=frame(@"Fix");
    fixModel.toolTip=@"仅在本次运行中固定 Sol 和 Astra 的对话模型。取消勾选或重启后恢复跟随 WorkBuddy。";
    [v addSubview:fixModel];
    modelHint=text(v,@"",frame(@"ModelHint"),12,NSFontWeightMedium,muted);
    modelHint.alignment=NSTextAlignmentRight;
    geminiEndpoint=valueRow(v,rows[2],frame(@"Gemini"));
    geminiEndpoint.toolTip=@"使用 Google AI Studio 密钥。Gemini 模型跟随 WorkBuddy，固定 GPT 不影响此地址。";
    text(v,layout[@"ProtocolText"],frame(@"Protocol"),13,NSFontWeightRegular,muted);

    box(v,frame(@"Images"),17,white);
    text(v,layout[@"ImageText"],frame(@"ImageTitle"),18,NSFontWeightSemibold,ink);
    mcpBadge=badge(v,frame(@"ImageBadge"));
    mode=text(v,@"",frame(@"Mode"),13.5,NSFontWeightRegular,muted);
    tip=text(v,@"",frame(@"Tip"),13.5,NSFontWeightRegular,teal);
    text(v,layout[@"ConsentText"],frame(@"Consent"),14,NSFontWeightMedium,ink);
    choice=[NSSegmentedControl segmentedControlWithLabels:layout[@"Choices"] trackingMode:NSSegmentSwitchTrackingSelectOne target:delegate action:@selector(choose:)];
    choice.segmentStyle=NSSegmentStyleRounded;
    choice.controlSize=NSControlSizeLarge;
    choice.font=[NSFont systemFontOfSize:13 weight:NSFontWeightMedium];
    choice.frame=frame(@"Segments");
    choice.selectedSegmentBezelColor=rgb(teal);
    choice.accessibilityLabel=layout[@"ConsentText"];
    [choice setToolTip:@"每个付费请求都需要手动确认" forSegment:0];
    [choice setToolTip:@"只对当前运行有效，退出后恢复每次确认" forSegment:1];
    [choice setToolTip:@"记住选择，重启后仍有效" forSegment:2];
    [v addSubview:choice];
    for(NSDictionary *spec in layout[@"Buttons"]){
        button(v,delegate,[spec[@"ID"] integerValue],spec[@"Text"],spec[@"Symbol"],boundsFor(spec[@"Frame"]));
    }
    buttons[@(WBUpdate)].toolTip=@"只检查适合本机的 Mac 版。确认后自动下载、校验、安装并重启。";
    buttons[@(WBPrompt)].toolTip=@"复制指定 openai_generate_image 的指令，在 WorkBuddy 里粘贴后补充图片描述。";
    buttons[@(WBGeminiPrompt)].toolTip=@"复制指定 gemini_generate_image 的指令，用 Google API 生成一张图片。";
    notice=text(v,@"",frame(@"Notice"),13,NSFontWeightRegular,muted);
    notice.lineBreakMode=NSLineBreakByWordWrapping;
    notice.maximumNumberOfLines=2;
    notice.cell.wraps=YES;
}

void wbRender(const char *data){
    NSDictionary *s=[NSJSONSerialization JSONObjectWithData:[NSData dataWithBytes:data length:strlen(data)] options:0 error:nil];
    if(!s)return;
    version.stringValue=[@"本地工作台    /    " stringByAppendingString:s[@"Version"]];
    endpoint.stringValue=s[@"Address"];
    geminiEndpoint.stringValue=s[@"GeminiAddress"];
    buttons[@(WBGeminiModel)].toolTip=[@"复制 " stringByAppendingString:s[@"GeminiExample"]];
    if(!model.numberOfItems)[model addItemsWithTitles:s[@"Models"]];
    [model selectItemAtIndex:[s[@"ModelIndex"] integerValue]];
    BOOL fixed=[s[@"ModelFixed"] boolValue];
    fixModel.state=fixed?NSControlStateValueOn:NSControlStateValueOff;
    modelHint.stringValue=s[@"ModelHint"];
    modelHint.textColor=rgb(fixed?teal:muted);
    modelStatus.title=fixed?[@"GPT 固定  ·  " stringByAppendingString:model.titleOfSelectedItem]:@"模型  ·  跟随 WorkBuddy";
    summary.stringValue=s[@"Summary"];mode.stringValue=s[@"Mode"];tip.stringValue=s[@"Tip"];
    notice.stringValue=s[@"Notice"];notice.toolTip=notice.stringValue;
    NSRect note=frame(@"Notice");
    CGFloat height=MIN(NSHeight(note),[notice sizeThatFits:note.size].height+1);
    notice.frame=NSMakeRect(NSMinX(note),round(NSMidY(note)-height/2),NSWidth(note),height);
    colorBadge(chatBadge,s[@"Chat"],[s[@"Healthy"] boolValue]);
    colorBadge(mcpBadge,s[@"MCP"],[s[@"Ready"] boolValue]);
    buttons[@(WBShare)].title=s[@"ShareAction"];
    buttons[@(WBConnect)].title=s[@"ConfigAction"];
    buttons[@(WBUpdate)].title=s[@"UpdateAction"];
    buttons[@(WBUpdate)].enabled=![s[@"Updating"] boolValue];
    buttons[@(WBTest)].enabled=![s[@"Checking"] boolValue];
    buttons[@(WBTest)].title=s[@"TestAction"];
    choice.selectedSegment=[s[@"Choice"] integerValue];
    preferAI=[s[@"PreferAI"] boolValue];
    metrics.title=s[@"Summary"];
    mcpStatus.title=[@"生图 MCP  ·  " stringByAppendingString:s[@"MCP"]];
    credential.title=s[@"Mode"];
}

@interface WBApplication : NSObject<NSApplicationDelegate>
@property(nonatomic,strong) NSTimer *ticker;
@end
@implementation WBApplication
-(void)show:(id)sender {bringForward();wbAction(WBRefresh,0);}
-(void)performControl:(id)sender {if(!NSApp.modalWindow)wbAction((int)[sender tag],0);}
-(void)selectModel:(NSPopUpButton *)sender{
    NSInteger next=sender.indexOfSelectedItem;
    if(!NSApp.modalWindow && next>=0 && next<sender.numberOfItems)wbAction(WBModelPicker,(int)next);
}
-(void)choose:(NSSegmentedControl *)sender{
    NSInteger next=sender.selectedSegment;
    if(next>=0 && next<3)wbAction(WBAsk+(int)next,0);
}
-(void)exitProxy:(id)sender{if(!NSApp.modalWindow)wbClose();}
-(NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)app{
    if(NSApp.modalWindow)return NSTerminateCancel;
    return NSTerminateNow;
}
-(BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)flag {
    if(!NSApp.modalWindow)[self show:nil];
    return NO;
}
-(BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)app{return NO;}
-(void)buildMenus{
    NSMenu *main=[NSMenu new];
    NSMenuItem *root=[main addItemWithTitle:@"WorkBuddy Proxy" action:nil keyEquivalent:@""];
    NSMenu *menu=[[NSMenu alloc] initWithTitle:@"WorkBuddy Proxy"];
    root.submenu=menu;
    [menu addItemWithTitle:@"显示主窗口" action:@selector(show:) keyEquivalent:@"1"].target=self;
    NSMenuItem *update=[menu addItemWithTitle:@"检查并更新…" action:@selector(performControl:) keyEquivalent:@""];
    update.target=self;update.tag=WBUpdate;
    [menu addItem:NSMenuItem.separatorItem];
    [menu addItemWithTitle:@"隐藏 WorkBuddy Proxy" action:@selector(hide:) keyEquivalent:@"h"];
    [menu addItemWithTitle:@"退出 WorkBuddy Proxy" action:@selector(exitProxy:) keyEquivalent:@"q"].target=self;
    NSMenu *window=[[NSMenu alloc] initWithTitle:@"窗口"];
    [main addItemWithTitle:@"窗口" action:nil keyEquivalent:@""].submenu=window;
    [window addItemWithTitle:@"最小化" action:@selector(performMiniaturize:) keyEquivalent:@"m"];
    [window addItemWithTitle:@"关闭窗口" action:@selector(performClose:) keyEquivalent:@"w"];
    [window addItemWithTitle:@"显示主窗口" action:@selector(show:) keyEquivalent:@""].target=self;
    NSApp.mainMenu=main;
    item=[NSStatusBar.systemStatusBar statusItemWithLength:NSVariableStatusItemLength];
    item.button.title=@"WB";item.button.toolTip=@"WorkBuddy Proxy · 本机对话和生图";
    NSMenu *bar=[[NSMenu alloc] initWithTitle:@"WorkBuddy Proxy"];
    bar.autoenablesItems=NO;
    NSMenuItem *(^row)(NSString *,SEL,int)=^NSMenuItem *(NSString *title, SEL action,int tag){
        NSMenuItem *r=[bar addItemWithTitle:title action:action keyEquivalent:@""];
        if(action)r.target=self;
        r.tag=tag;r.enabled=action!=NULL;
        return r;
    };
    row(@"显示 WorkBuddy Proxy",@selector(show:),0);
    [bar addItem:NSMenuItem.separatorItem];
    metrics=row(@"对话",NULL,0);
    modelStatus=row(@"模型",NULL,0);
    mcpStatus=row(@"生图 MCP",NULL,0);
    credential=row(@"密钥复用",NULL,0);
    [bar addItem:NSMenuItem.separatorItem];
    row(@"打开 WorkBuddy AI",@selector(performControl:),WBLaunch);
    row(@"复制 GPT 生图指令",@selector(performControl:),WBPrompt);
    row(@"复制 Nano Banana 指令",@selector(performControl:),WBGeminiPrompt);
    row(@"打开图片文件夹",@selector(performControl:),WBFolder);
    [bar addItem:NSMenuItem.separatorItem];
    row(@"退出 WorkBuddy Proxy",@selector(exitProxy:),0);
    item.menu=bar;
}
-(void)applicationDidFinishLaunching:(NSNotification *)notification{
    // The Finder icon cache can outlive an in-place replacement. Read this
    // bundle directly for both the Dock tile and the dashboard header.
    NSURL *url=[NSBundle.mainBundle URLForResource:@"Proxy" withExtension:@"icns"];
    NSImage *logo=url?[[NSImage alloc] initWithContentsOfURL:url]:nil;
    if(logo.valid)NSApp.applicationIconImage=logo;
    [self buildMenus];
    buildWindow(self);
    wbAction(WBRefresh,0);
    bringForward();
    self.ticker=[NSTimer scheduledTimerWithTimeInterval:0.8 repeats:YES block:^(NSTimer *timer){
        if(!stopping && !NSApp.modalWindow)wbTick();
    }];
    wbLaunch(preferAI,0);
}
@end

void wbRun(const char *spec){
    @autoreleasepool{
        layout=[NSJSONSerialization JSONObjectWithData:[NSData dataWithBytes:spec length:strlen(spec)] options:0 error:nil];
        if(!layout){wbAlert("无法加载窗口布局。");return;}
        NSApplication *app=[NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyRegular];
        __attribute__((objc_precise_lifetime)) WBApplication *delegate=[WBApplication new];
        app.delegate=delegate;
        [app run];
        [delegate.ticker invalidate];
        app.delegate=nil;
    }
}
