// Swing.java - the Java census's window (W45-S07): with an X display and
// AWT's X11 library (scripts/java-xawt.sh's libawt_xawt.so), a Swing frame
// with a text field and a button opens, the button is clicked through
// AWT's Robot, and a pixel inside the frame is read back. Prints
// "java: swing ..." lines and fails unless the click arrived and the panel
// drew (BUG-0175); tests/runtimes/java.sh runs it only when DISPLAY
// is set. Docs: docs/04-plan/waves/WAVE-45-java.md (S07).
import java.awt.Color;
import java.awt.Point;
import java.awt.Robot;
import java.awt.Toolkit;
import java.awt.event.InputEvent;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import javax.swing.JButton;
import javax.swing.JFrame;
import javax.swing.JPanel;
import javax.swing.JTextField;
import javax.swing.SwingUtilities;

public class Swing {
    public static void main(String[] args) throws Exception {
        System.out.println("java: swing toolkit " + Toolkit.getDefaultToolkit().getClass().getSimpleName());
        CountDownLatch clicked = new CountDownLatch(1);
        JFrame[] frame = new JFrame[1];
        JButton[] button = new JButton[1];
        SwingUtilities.invokeAndWait(() -> {
            JFrame f = new JFrame("census");
            JPanel p = new JPanel();
            p.setBackground(new Color(0x20, 0x60, 0xa0));
            p.add(new JTextField("burrow", 12));
            JButton b = new JButton("Go");
            b.addActionListener(e -> clicked.countDown());
            p.add(b);
            f.setContentPane(p);
            f.setSize(320, 120);
            f.setLocation(40, 40);
            f.setVisible(true);
            frame[0] = f;
            button[0] = b;
        });
        Robot r = new Robot();
        r.setAutoDelay(50);
        for (int i = 0; i < 100 && !button[0].isShowing(); i++) {
            Thread.sleep(50);
        }
        r.waitForIdle();
        Point at = button[0].getLocationOnScreen();
        r.mouseMove(at.x + button[0].getWidth() / 2, at.y + button[0].getHeight() / 2);
        r.mousePress(InputEvent.BUTTON1_DOWN_MASK);
        r.mouseRelease(InputEvent.BUTTON1_DOWN_MASK);
        boolean ok = clicked.await(10, TimeUnit.SECONDS);
        System.out.println("java: swing clicked " + ok);
        Point corner = frame[0].getContentPane().getLocationOnScreen();
        Color c = null;
        for (int i = 0; i < 50; i++) { // the panel's paint may come after the click
            r.waitForIdle();
            c = r.getPixelColor(corner.x + 3, corner.y + 3);
            if (c.getRGB() == 0xff2060a0) {
                break;
            }
            Thread.sleep(100);
        }
        System.out.printf("java: swing pixel %02x%02x%02x%n", c.getRed(), c.getGreen(), c.getBlue());
        SwingUtilities.invokeAndWait(frame[0]::dispose);
        System.exit(ok && c.getRGB() == 0xff2060a0 ? 0 : 1); // BUG-0175: a blank window
    }
}
