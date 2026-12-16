//go:build windows

package powerpoint

import (
	"errors"
	"fmt"
	"time"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"

	"github.com/KurenNagata/slide-remote/internal/source"
)

const (
	powerPointProgID = "PowerPoint.Application"

	ppSlideShowDone   = 5
	ppPlaceholderBody = 2

	textCacheTTL = 3 * time.Second

	hresultSFalse               uint32 = 0x00000001
	hresultCallRejected         uint32 = 0x80010001
	hresultServerCallRetryLater uint32 = 0x8001010A
	hresultMKUnavailable        uint32 = 0x800401E3
	hresultClassString          uint32 = 0x800401F3
	hresultClassNotReg          uint32 = 0x80040154
)

var errCOMCommandFailed = errors.New("PowerPoint の操作に失敗しました")

type comBackend struct {
	cacheValid    bool
	cacheSlideID  int
	cacheFullName string
	cacheTitle    string
	cacheNote     string
	cacheAt       time.Time
}

// NewCOMBackend は Windows の COM(go-ole) で PowerPoint を操作する Backend を返す。
func NewCOMBackend() Backend {
	return &comBackend{}
}

func (b *comBackend) Init() error {
	err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
	if err != nil {
		if code, ok := oleErrorCode(err); ok && code == hresultSFalse {
			return nil
		}
		return err
	}
	return nil
}

func (b *comBackend) Close() {
	b.invalidateCache()
	ole.CoUninitialize()
}

func (b *comBackend) invalidateCache() {
	b.cacheValid = false
	b.cacheSlideID = 0
	b.cacheFullName = ""
	b.cacheTitle = ""
	b.cacheNote = ""
	b.cacheAt = time.Time{}
}

func (b *comBackend) Snapshot() (source.State, error) {
	app, unavailable, err := getActivePowerPoint()
	if err != nil {
		return source.State{}, wrapCOMError(err)
	}
	if unavailable || app == nil {
		b.invalidateCache()
		return source.State{App: defaultAppName}, nil
	}
	defer app.Release()

	windows, err := getDispatchProp(app, "SlideShowWindows")
	if err != nil {
		return source.State{}, wrapCOMError(err)
	}
	if windows == nil {
		b.invalidateCache()
		return source.State{App: defaultAppName}, nil
	}
	defer windows.Release()

	winCount, err := getIntProp(windows, "Count")
	if err != nil {
		return source.State{}, wrapCOMError(err)
	}
	if winCount <= 0 {
		b.invalidateCache()
		return source.State{App: defaultAppName}, nil
	}

	win, err := callDispatchMethod(windows, "Item", 1)
	if err != nil {
		return source.State{}, wrapCOMError(err)
	}
	if win == nil {
		b.invalidateCache()
		return source.State{App: defaultAppName}, nil
	}
	defer win.Release()

	view, err := getDispatchProp(win, "View")
	if err != nil {
		return source.State{}, wrapCOMError(err)
	}
	if view == nil {
		b.invalidateCache()
		return source.State{App: defaultAppName}, nil
	}
	defer view.Release()

	viewState, err := getIntProp(view, "State")
	if err != nil {
		return source.State{}, wrapCOMError(err)
	}
	if viewState == ppSlideShowDone {
		return source.State{}, ErrKeep
	}

	slide, err := getDispatchProp(view, "Slide")
	if err != nil {
		return source.State{}, wrapCOMError(err)
	}
	if slide == nil {
		return source.State{}, ErrKeep
	}
	defer slide.Release()

	page, err := getIntProp(slide, "SlideIndex")
	if err != nil {
		return source.State{}, wrapCOMError(err)
	}

	pres, err := getDispatchProp(win, "Presentation")
	if err != nil {
		return source.State{}, wrapCOMError(err)
	}
	if pres == nil {
		return source.State{}, ErrKeep
	}
	defer pres.Release()

	slides, err := getDispatchProp(pres, "Slides")
	if err != nil {
		return source.State{}, wrapCOMError(err)
	}
	if slides == nil {
		return source.State{}, ErrKeep
	}
	defer slides.Release()

	total, err := getIntProp(slides, "Count")
	if err != nil {
		return source.State{}, wrapCOMError(err)
	}

	slideID, slideIDErr := getIntProp(slide, "SlideID")
	if slideIDErr != nil && isRetryableCOMError(slideIDErr) {
		return source.State{}, wrapCOMError(slideIDErr)
	}
	fullName, fullNameErr := getStringProp(pres, "FullName")
	if fullNameErr != nil && isRetryableCOMError(fullNameErr) {
		return source.State{}, wrapCOMError(fullNameErr)
	}

	now := time.Now()
	canUseCache := b.cacheValid &&
		slideIDErr == nil &&
		fullNameErr == nil &&
		b.cacheSlideID == slideID &&
		b.cacheFullName == fullName &&
		now.Sub(b.cacheAt) < textCacheTTL

	var title, note string
	if canUseCache {
		title = b.cacheTitle
		note = b.cacheNote
	} else {
		title, err = readSlideTitle(slide)
		if err != nil {
			return source.State{}, wrapCOMError(err)
		}
		note, err = readSlideNote(slide)
		if err != nil {
			return source.State{}, wrapCOMError(err)
		}
		if slideIDErr == nil && fullNameErr == nil {
			b.cacheValid = true
			b.cacheSlideID = slideID
			b.cacheFullName = fullName
			b.cacheTitle = title
			b.cacheNote = note
			b.cacheAt = now
		} else {
			b.invalidateCache()
		}
	}

	return source.State{
		App:   defaultAppName,
		Title: title,
		Note:  note,
		Page:  page,
		Total: total,
	}, nil
}

func (b *comBackend) Next() error {
	return b.navigate("Next")
}

func (b *comBackend) Prev() error {
	return b.navigate("Previous")
}

func (b *comBackend) navigate(method string) error {
	app, unavailable, err := getActivePowerPoint()
	if err != nil {
		return errCOMCommandFailed
	}
	if unavailable || app == nil {
		return nil
	}
	defer app.Release()

	windows, err := getDispatchProp(app, "SlideShowWindows")
	if err != nil {
		return errCOMCommandFailed
	}
	if windows == nil {
		return nil
	}
	defer windows.Release()

	winCount, err := getIntProp(windows, "Count")
	if err != nil {
		return errCOMCommandFailed
	}
	if winCount <= 0 {
		return nil
	}

	win, err := callDispatchMethod(windows, "Item", 1)
	if err != nil {
		return errCOMCommandFailed
	}
	if win == nil {
		return nil
	}
	defer win.Release()

	view, err := getDispatchProp(win, "View")
	if err != nil {
		return errCOMCommandFailed
	}
	if view == nil {
		return nil
	}
	defer view.Release()

	// 忙しくて拒否された呼び出しは実行されていないので、少し待ってやり直せる。
	var v *ole.VARIANT
	for attempt := 0; ; attempt++ {
		v, err = oleutil.CallMethod(view, method)
		if v != nil {
			_ = v.Clear()
		}
		if err == nil || !isRetryableCOMError(err) || attempt == 4 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		return errCOMCommandFailed
	}
	return nil
}

func getActivePowerPoint() (*ole.IDispatch, bool, error) {
	unk, err := oleutil.GetActiveObject(powerPointProgID)
	if err != nil {
		if isRetryableCOMError(err) {
			return nil, false, err
		}
		if isPowerPointUnavailable(err) {
			return nil, true, nil
		}
		return nil, false, err
	}
	if unk == nil {
		return nil, true, nil
	}
	defer unk.Release()

	app, err := unk.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return nil, false, err
	}
	if app == nil {
		return nil, true, nil
	}
	return app, false, nil
}

func readSlideTitle(slide *ole.IDispatch) (string, error) {
	shapes, err := getDispatchProp(slide, "Shapes")
	if err != nil {
		return "", err
	}
	if shapes == nil {
		return "", nil
	}
	defer shapes.Release()

	placeholderTitle := ""
	hasTitle, err := getTriStateProp(shapes, "HasTitle")
	if err != nil && isRetryableCOMError(err) {
		return "", err
	}
	if err == nil && hasTitle {
		titleShape, titleErr := getDispatchProp(shapes, "Title")
		if titleErr != nil && isRetryableCOMError(titleErr) {
			return "", titleErr
		}
		if titleErr == nil && titleShape != nil {
			text, textErr := readShapeText(titleShape)
			titleShape.Release()
			if textErr != nil && isRetryableCOMError(textErr) {
				return "", textErr
			}
			if textErr == nil {
				placeholderTitle = text
			}
		}
	}

	if title := PickTitle(placeholderTitle, nil); title != "" {
		return title, nil
	}

	count, err := getIntProp(shapes, "Count")
	if err != nil {
		if isRetryableCOMError(err) {
			return "", err
		}
		return "", nil
	}

	var textShapes []TextShape
	for i := 1; i <= count; i++ {
		ts, ok, itemErr := readTextShapeAt(shapes, i)
		if itemErr != nil && isRetryableCOMError(itemErr) {
			return "", itemErr
		}
		if ok {
			textShapes = append(textShapes, ts)
		}
	}
	return PickTitle(placeholderTitle, textShapes), nil
}

func readTextShapeAt(shapes *ole.IDispatch, index int) (TextShape, bool, error) {
	sh, err := callDispatchMethod(shapes, "Item", index)
	if err != nil {
		return TextShape{}, false, err
	}
	if sh == nil {
		return TextShape{}, false, nil
	}
	defer sh.Release()

	text, err := readShapeText(sh)
	if err != nil {
		return TextShape{}, false, err
	}
	if text == "" {
		return TextShape{}, false, nil
	}

	top, err := getFloat64Prop(sh, "Top")
	if err != nil {
		return TextShape{}, false, err
	}
	left, err := getFloat64Prop(sh, "Left")
	if err != nil {
		return TextShape{}, false, err
	}
	return TextShape{Text: text, Top: top, Left: left}, true, nil
}

func readSlideNote(slide *ole.IDispatch) (string, error) {
	hasNotes, err := getTriStateProp(slide, "HasNotesPage")
	if err != nil {
		if isRetryableCOMError(err) {
			return "", err
		}
		return "", nil
	}
	if !hasNotes {
		return "", nil
	}

	notesPage, err := getDispatchProp(slide, "NotesPage")
	if err != nil {
		if isRetryableCOMError(err) {
			return "", err
		}
		return "", nil
	}
	if notesPage == nil {
		return "", nil
	}
	defer notesPage.Release()

	notesShapes, err := getDispatchProp(notesPage, "Shapes")
	if err != nil {
		if isRetryableCOMError(err) {
			return "", err
		}
		return "", nil
	}
	if notesShapes == nil {
		return "", nil
	}
	defer notesShapes.Release()

	placeholders, err := getDispatchProp(notesShapes, "Placeholders")
	if err != nil {
		if isRetryableCOMError(err) {
			return "", err
		}
		return "", nil
	}
	if placeholders == nil {
		return "", nil
	}
	defer placeholders.Release()

	count, err := getIntProp(placeholders, "Count")
	if err != nil {
		if isRetryableCOMError(err) {
			return "", err
		}
		return "", nil
	}

	for i := 1; i <= count; i++ {
		note, found, phErr := readNotePlaceholderAt(placeholders, i)
		if phErr != nil && isRetryableCOMError(phErr) {
			return "", phErr
		}
		if found {
			return NormalizeText(note), nil
		}
	}
	return "", nil
}

func readNotePlaceholderAt(placeholders *ole.IDispatch, index int) (string, bool, error) {
	ph, err := callDispatchMethod(placeholders, "Item", index)
	if err != nil {
		return "", false, err
	}
	if ph == nil {
		return "", false, nil
	}
	defer ph.Release()

	pf, err := getDispatchProp(ph, "PlaceholderFormat")
	if err != nil {
		return "", false, err
	}
	if pf == nil {
		return "", false, nil
	}
	defer pf.Release()

	phType, err := getIntProp(pf, "Type")
	if err != nil {
		return "", false, err
	}
	if phType != ppPlaceholderBody {
		return "", false, nil
	}

	text, err := readShapeText(ph)
	if err != nil {
		return "", false, err
	}
	return text, true, nil
}

func readShapeText(shape *ole.IDispatch) (string, error) {
	hasTF, err := getTriStateProp(shape, "HasTextFrame")
	if err != nil {
		return "", err
	}
	if !hasTF {
		return "", nil
	}

	tf, err := getDispatchProp(shape, "TextFrame")
	if err != nil {
		return "", err
	}
	if tf == nil {
		return "", nil
	}
	defer tf.Release()

	hasText, err := getTriStateProp(tf, "HasText")
	if err != nil {
		return "", err
	}
	if !hasText {
		return "", nil
	}

	tr, err := getDispatchProp(tf, "TextRange")
	if err != nil {
		return "", err
	}
	if tr == nil {
		return "", nil
	}
	defer tr.Release()

	return getStringProp(tr, "Text")
}

func getDispatchProp(disp *ole.IDispatch, name string, params ...any) (*ole.IDispatch, error) {
	v, err := oleutil.GetProperty(disp, name, params...)
	if err != nil {
		return nil, err
	}
	return variantToDispatch(v), nil
}

func callDispatchMethod(disp *ole.IDispatch, name string, params ...any) (*ole.IDispatch, error) {
	v, err := oleutil.CallMethod(disp, name, params...)
	if err != nil {
		return nil, err
	}
	return variantToDispatch(v), nil
}

func variantToDispatch(v *ole.VARIANT) *ole.IDispatch {
	if v == nil {
		return nil
	}
	child := v.ToIDispatch()
	if child == nil {
		_ = v.Clear()
		return nil
	}
	// ToIDispatch は AddRef しないため、child.Release() のみを呼び v.Clear() は呼ばない。
	return child
}

func getStringProp(disp *ole.IDispatch, name string) (string, error) {
	v, err := oleutil.GetProperty(disp, name)
	if err != nil {
		return "", err
	}
	defer func() { _ = v.Clear() }()
	return v.ToString(), nil
}

func getIntProp(disp *ole.IDispatch, name string) (int, error) {
	v, err := oleutil.GetProperty(disp, name)
	if err != nil {
		return 0, err
	}
	defer func() { _ = v.Clear() }()
	n, ok := variantToInt(v)
	if !ok {
		return 0, fmt.Errorf("property %s is not an integer", name)
	}
	return n, nil
}

func getFloat64Prop(disp *ole.IDispatch, name string) (float64, error) {
	v, err := oleutil.GetProperty(disp, name)
	if err != nil {
		return 0, err
	}
	defer func() { _ = v.Clear() }()
	f, ok := variantToFloat64(v)
	if !ok {
		return 0, fmt.Errorf("property %s is not a number", name)
	}
	return f, nil
}

func getTriStateProp(disp *ole.IDispatch, name string) (bool, error) {
	v, err := oleutil.GetProperty(disp, name)
	if err != nil {
		return false, err
	}
	defer func() { _ = v.Clear() }()
	return variantToTriStateTrue(v), nil
}

func variantToInt(v *ole.VARIANT) (int, bool) {
	switch val := v.Value().(type) {
	case int8:
		return int(val), true
	case int16:
		return int(val), true
	case int32:
		return int(val), true
	case int64:
		return int(val), true
	case int:
		return val, true
	case uint8:
		return int(val), true
	case uint16:
		return int(val), true
	case uint32:
		return int(val), true
	case uint64:
		return int(val), true
	default:
		return 0, false
	}
}

func variantToFloat64(v *ole.VARIANT) (float64, bool) {
	switch val := v.Value().(type) {
	case float32:
		return float64(val), true
	case float64:
		return val, true
	case int16:
		return float64(val), true
	case int32:
		return float64(val), true
	case int64:
		return float64(val), true
	case int:
		return float64(val), true
	default:
		return 0, false
	}
}

func variantToTriStateTrue(v *ole.VARIANT) bool {
	switch val := v.Value().(type) {
	case bool:
		return val
	case int16:
		return val == -1
	case int32:
		return val == -1
	case int64:
		return val == -1
	case int:
		return val == -1
	default:
		return int32(v.Val) == -1
	}
}

func oleErrorCode(err error) (uint32, bool) {
	var oleErr *ole.OleError
	if errors.As(err, &oleErr) {
		return uint32(oleErr.Code()), true
	}
	return 0, false
}

func isRetryableCOMError(err error) bool {
	code, ok := oleErrorCode(err)
	if !ok {
		return false
	}
	return code == hresultCallRejected || code == hresultServerCallRetryLater
}

func isPowerPointUnavailable(err error) bool {
	code, ok := oleErrorCode(err)
	if !ok {
		return false
	}
	return code == hresultMKUnavailable || code == hresultClassString || code == hresultClassNotReg
}

func wrapCOMError(err error) error {
	if err == nil {
		return nil
	}
	if isRetryableCOMError(err) {
		return fmt.Errorf("powerpoint busy: %w", ErrKeep)
	}
	return err
}
