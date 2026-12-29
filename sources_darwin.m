//go:build darwin && cgo

#import <Cocoa/Cocoa.h>

// Use explicit menu items so the selected index remains stable even for
// duplicate labels. The menu and tooltips retain the full text.
static NSPopUpButton *sourceRow(NSView *box, CGFloat y, NSString *name, NSArray *titles, NSInteger selected) {
    if (![titles isKindOfClass:NSArray.class] || selected < 0 || selected >= (NSInteger)titles.count) return nil;
    NSTextField *label = [NSTextField labelWithString:name];
    label.frame = NSMakeRect(2, y+30, NSWidth(box.bounds)-4, 20);
    label.lineBreakMode = NSLineBreakByTruncatingTail;
    label.toolTip = name;
    [box addSubview:label];

    NSPopUpButton *popup = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(0, y, NSWidth(box.bounds), 28)
                                                     pullsDown:NO];
    popup.accessibilityLabel = name;
    popup.menu.autoenablesItems = NO;
    popup.cell.lineBreakMode = NSLineBreakByTruncatingMiddle;
    for (NSString *title in titles) {
        NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:title action:nil keyEquivalent:@""];
        item.toolTip = title;
        [popup.menu addItem:item];
    }
    [popup selectItemAtIndex:selected];
    [box addSubview:popup];
    return popup;
}

int wbSelectSources(const char *json, int *openAI, int *google) {
    @autoreleasepool {
        NSData *data = [NSData dataWithBytes:json length:strlen(json)];
        NSDictionary *o = [NSJSONSerialization JSONObjectWithData:data options:0 error:NULL];
        if (!o) return 0;
        NSView *box = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 444, 116)];
        NSPopUpButton *gpt = sourceRow(box, 64, o[@"OpenAILabel"], o[@"OpenAI"], [o[@"OpenAIIndex"] integerValue]);
        NSPopUpButton *gemini = sourceRow(box, 2, o[@"GoogleLabel"], o[@"Google"], [o[@"GoogleIndex"] integerValue]);
        if (!gpt || !gemini) return 0;

        NSAlert *alert = [NSAlert new];
        alert.messageText = o[@"Title"];
        alert.informativeText = o[@"Detail"];
        alert.accessoryView = box;
        NSButton *cancel = [alert addButtonWithTitle:o[@"Cancel"]];
        NSButton *save = [alert addButtonWithTitle:o[@"Save"]];
        cancel.keyEquivalent = @"\r";
        save.keyEquivalent = @"";
        if ([alert runModal] != NSAlertSecondButtonReturn) return 0;
        if (gpt.indexOfSelectedItem < 0 || gemini.indexOfSelectedItem < 0) return 0;
        *openAI = (int)gpt.indexOfSelectedItem;
        *google = (int)gemini.indexOfSelectedItem;
        return 1;
    }
}

// Only the alternate button authorizes a charge. Return, timeout, dismiss
// and errors all leave the request unapproved.
CFUserNotificationRef wbCreateImageApproval(const char *message) {
    @autoreleasepool {
        NSDictionary *options = @{
            (__bridge NSString *)kCFUserNotificationAlertHeaderKey: @"WorkBuddy Proxy · 允许生成一张图片？",
            (__bridge NSString *)kCFUserNotificationAlertMessageKey: @(message),
            (__bridge NSString *)kCFUserNotificationDefaultButtonTitleKey: @"取消",
            (__bridge NSString *)kCFUserNotificationAlternateButtonTitleKey: @"生成 1 张"
        };
        SInt32 error = 0;
        CFUserNotificationRef alert = CFUserNotificationCreate(NULL, 90, kCFUserNotificationCautionAlertLevel,
                                                                 &error, (__bridge CFDictionaryRef)options);
        if (error && alert) {
            CFRelease(alert);
            return NULL;
        }
        return alert;
    }
}
